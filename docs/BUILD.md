# Сборка

Нужны Linux, Go 1.24+, bash, tar, gzip, curl, Python 3.

```
./build.sh                    # собрать версию из файла VERSION
./build.sh 1.2.0              # собрать версию 1.2.0
./build.sh 1.2.0 --publish    # собрать и выпустить на GitHub, нужен gh
```

Архивы появятся в `dist/`. С ключом `--publish` скрипт покажет изменения, спросит описание и подтверждение, затем сделает коммит из **всех** изменений в папке, отправит его и создаст выпуск.

Английская страница `en.html` делается при сборке из русской по словарю `lang/en.tsv`. Если строка не переведена, сборка остановится. Список недостающих: `python3 tools/i18n.py missing`.

Крупные чужие программы в репозиторий не входят. Если папки `vendor/` нет, скрипт скачает их из прошлого выпуска и сверит с `vendor.sha256`. Если заменили их своими, обновите `vendor.sha256`:

| Файл | Что внутри |
|---|---|
| `ca.crt` | корневые сертификаты в формате PEM |
| `agh.tgz` | `AdGuardHome` (linux/armv7), `ca.crt`, `data/filters/1.txt` со списком AdGuard DNS filter |
| `usb.tgz` | содержимое `/obt` и метка `.obt`: `sbin/smbd`, `bin/smbpasswd`, `bin/ntfs-3g`, `bin/ntfsfix`, `sbin/mount.exfat-fuse`, `sbin/fsck.fat`, их библиотеки из Entware armv7 и `etc/smb.conf` |
| `entware.tgz` | `ew/fuse2fs`, `ew/mke2fs`, `ew/e2fsck` и `ew/root.tgz` с начальным набором `/opt` |
| `xray.gz` | программа xray для armv7 |
| `sing-box.gz` | программа sing-box для armv7 |

Программы в `usb.tgz` взяты из Entware, где собраны для `/opt`. Эта папка нужна самому Entware, поэтому внутри файлов `/opt/` и `/opt:` заменены на `/obt/` и `/obt:` той же длины.

Samba нужна именно 4.13: версии 4.14 и новее не работают на ядре 3.4 этого роутера.

В ядре роутера нет ext4, поэтому образ Entware подключает `fuse2fs`. Программы собраны статически компилятором `zig cc -target arm-linux-musleabi -mcpu=generic+v7a`:

```
# libfuse 2.9.9, исправление tools/libfuse-2.9.9-nopath.patch: иначе остаются файлы .fuse_hidden
./configure --host=arm-linux-musleabi --prefix=ПАПКА --disable-shared --enable-static --disable-util --disable-example \
  CFLAGS="-Os -D_FILE_OFFSET_BITS=64"
# e2fsprogs 1.47.3, исправление tools/fuse2fs-1.47.3-musl.patch
./configure --host=arm-linux-musleabi --enable-fuse2fs --disable-nls --disable-uuidd --disable-debugfs --disable-imager \
  --disable-resizer --disable-defrag --disable-e2initrd-helper --without-libarchive LIBS=-lpthread \
  CFLAGS="-Os -ffunction-sections -fdata-sections -IПАПКА/include -D_FILE_OFFSET_BITS=64" LDFLAGS="-static -LПАПКА/lib -Wl,--gc-sections -s"
# в конец lib/config.h: #define _LARGEFILE64_SOURCE, HAVE_LSEEK64 и HAVE_LSEEK64_PROTOTYPE
```

Начальный набор: `opkg`, `entware-opt`, `wget-nossl` и `busybox` с зависимостями из `bin.entware.net/armv7sf-k3.2`, `/opt/bin/sh` указывает на `busybox`, у `root` в `/opt/etc/passwd` пароль закрыт. В `/opt/etc/b315-base` список пакетов, которые страница не даёт удалить.

xray собран из исходников v26.10.31 с исправлением: без него на 32-битных системах он падает при запуске WireGuard.

```
git clone --depth 1 -b v26.10.31 https://github.com/XTLS/Xray-core && cd Xray-core
git apply ПУТЬ/tools/xray-wireguard-32bit.patch
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -buildvcs=false -ldflags "-s -w -buildid=" -o xray ./main
```

В sing-box WireGuard не работает: нужна сборка с `with_gvisor`, она на несколько мегабайт больше.

sing-box собран из исходников v1.14.11:

```
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath \
  -ldflags "-s -w -checklinkname=0 -X github.com/sagernet/sing-box/constant.Version=1.14.11" \
  -tags with_utls,with_quic,with_wireguard,with_clash_api ./cmd/sing-box
```

## Устройство

- `router/scripts`: службы роутера, лежат в `/data`, запускаются из `/app/webroot/webui_init.sh`.
- `router/web`: страница и её API (busybox httpd, порт 5080).
- `router/install.sh`: установка и удаление, выполняется на роутере.
- `b315ctl`: помощник на Go для подписок и настроек VPN, SMS и AT-команд.
- `installer`: установщик для компьютера, в `unlock.go` подготовка роутера с заводской прошивкой. `gui.go` и `gui.html`: окно (страница на 127.0.0.1), `tui.go`: меню в терминале, `items.go`: общий для них список частей. Проверка передачи на живом роутере: `B315_HOST=192.168.8.1 go test -run Live -v .`
