# Сборка

Нужны Linux, Go 1.24+, bash, tar, gzip, curl, Python 3.

```
./build.sh                    # собрать версию из файла VERSION
./build.sh 1.2.0              # собрать версию 1.2.0
./build.sh 1.2.0 --publish    # собрать и выпустить на GitHub, нужен gh
```

Архивы появятся в `dist/`. С ключом `--publish` скрипт покажет изменения, спросит описание и подтверждение, затем сделает коммит из **всех** изменений в папке, отправит его и создаст выпуск.

Крупные чужие программы в репозиторий не входят. Если папки `vendor/` нет, скрипт скачает их из прошлого выпуска и сверит с `vendor.sha256`. Если заменили их своими, обновите `vendor.sha256`:

| Файл | Что внутри |
|---|---|
| `ca.crt` | корневые сертификаты в формате PEM |
| `agh.tgz` | `AdGuardHome` (linux/armv7), `ca.crt`, `data/filters/1.txt` со списком AdGuard DNS filter |
| `usb.tgz` | содержимое `/opt`: `sbin/smbd`, `bin/smbpasswd`, `bin/ntfs-3g`, `bin/ntfsfix`, `sbin/mount.exfat-fuse`, `sbin/fsck.fat`, их библиотеки из Entware armv7 и `etc/smb.conf` |
| `xray.gz` | программа xray для armv7 |
| `sing-box.gz` | программа sing-box для armv7 |

Samba нужна именно 4.13: версии 4.14 и новее не работают на ядре 3.4 этого роутера.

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
- `installer`: установщик для компьютера, в `unlock.go` подготовка роутера с заводской прошивкой. Проверка передачи на живом роутере: `B315_HOST=192.168.8.1 go test -run Live -v .`
