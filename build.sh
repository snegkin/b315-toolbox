#!/bin/bash
# Сборка и выпуск B315 Toolbox.
#   ./build.sh                    собрать версию из файла VERSION
#   ./build.sh 1.2.0              собрать версию 1.2.0
#   ./build.sh 1.2.0 --publish    собрать, затем коммит, отправка и выпуск на GitHub (с подтверждением)
#   --installer-only              изменился только установщик: роутеры не увидят обновления
set -euo pipefail
cd "$(dirname "$0")"

VENDOR_FROM=1.5.0   # выпуск, из которого берутся чужие программы, если папки vendor нет
REPO=snegkin/b315-toolbox
section() { awk -v v="$V" '/^## /{p=($2==v);next} p' "$1"; }
die() { echo "Ошибка: $*" >&2; exit 1; }

V=""; PUBLISH=0; ONLY=0
for a in "$@"; do
  case "$a" in
    --publish) PUBLISH=1 ;;
    --installer-only) ONLY=1 ;;
    -h|--help) sed -n '2,6s/^# \{0,1\}//p' "$0"; exit 0 ;;
    -*) die "неизвестный ключ $a" ;;
    *) [ -z "$V" ] || die "версия указана дважды"; V=$a ;;
  esac
done
V=${V:-$(cat VERSION)}
[[ $V =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "версия должна быть вида 1.2.0"
for c in go tar gzip python3 sha256sum curl; do command -v $c > /dev/null || die "не найдена программа $c"; done

if [ $PUBLISH = 1 ]; then # всё, что может помешать, проверяем до сборки
  command -v gh > /dev/null && gh auth status > /dev/null 2>&1 || die "для публикации нужен GitHub CLI: gh auth login"
  [ "$(git branch --show-current)" = main ] || die "публиковать можно только из ветки main"
  git fetch -q --tags origin main
  [ -z "$(git rev-list HEAD..origin/main)" ] || die "на GitHub есть новые коммиты, сначала git pull"
  [ -z "$(git tag -l "v$V")" ] || die "версия $V уже выпущена"
  P=$(head -n 1 b315ctl/parts.txt)
  [ "$P" = "$V" ] || gh release view "v$P" --repo "$REPO" --json assets -q '.assets[].name' | grep -qx xray.gz || die "в выпуске $P нет программ для страницы: поставьте $V первой строкой b315ctl/parts.txt"
fi

KEY=${B315_UPDATE_KEY:-private/update.key}   # подпись обновлений; папка private не в git
MIN=1.4.4   # с версий старше кнопкой не обновиться. Поднять, если нужны новые файлы из vendor
sign_update() { # описание обновления и подпись
  python3 - "$V" "$MIN" "$1" <<'PY'
import hashlib, json, sys
b = open("dist/b315-router.tgz", "rb").read()
v, m, n = sys.argv[1:]
def log(f): # последние пять версий
    return ("## " + "\n## ".join(open(f, encoding="utf-8").read().split("\n## ")[1:6])).strip()
json.dump({"v": v, "min": m, "sha256": hashlib.sha256(b).hexdigest(), "size": len(b), "notes": n, "log": log("CHANGELOG.md"), "log_en": log("CHANGELOG.en.md")}, open("dist/update.json", "w"), ensure_ascii=False)
PY
  [ "$(wc -c < dist/update.json)" -le 15000 ] || die "update.json больше 15 КБ: роутер принимает до 16. Сократите CHANGELOG.md"
  openssl pkeyutl -sign -inkey "$KEY" -rawin -in dist/update.json | base64 -w0 > dist/update.sig
}
if [ -f "$KEY" ]; then
  [ "$(openssl pkey -in "$KEY" -pubout -outform DER | tail -c 32 | base64)" = "$(cat b315ctl/update.pub)" ] || die "ключ $KEY не подходит к b315ctl/update.pub"
else
  [ $PUBLISH = 0 ] || die "нет ключа подписи обновлений: $KEY"
  echo "Нет ключа подписи: файлы для кнопки «Обновить» не подписываю"
fi

T=$(mktemp -d)
keep_update() { # описание обновления берём из последнего выпуска: архив роутеры качают из выпуска, названного в нём
  local u=https://github.com/$REPO/releases f old
  for f in update.json update.sig; do curl -fsSL --retry 3 -o "$T/$f" "$u/latest/download/$f" || die "не скачался $f последнего выпуска"; done
  base64 -d "$T/update.sig" > "$T/sig"
  { printf '\x30\x2a\x30\x05\x06\x03\x2b\x65\x70\x03\x21\x00'; base64 -d b315ctl/update.pub; } > "$T/pub.der"
  openssl pkeyutl -verify -pubin -inkey "$T/pub.der" -keyform DER -rawin -in "$T/update.json" -sigfile "$T/sig" > /dev/null || die "подпись update.json последнего выпуска не сходится"
  old=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["v"])' "$T/update.json")
  git diff --quiet "v$old" -- router b315ctl || die "после $old изменились router или b315ctl: выпускайте без --installer-only"
  curl -fsSLI -o /dev/null "$u/download/v$old/b315-router.tgz" || die "в выпуске $old нет b315-router.tgz"
  cp "$T/update.json" "$T/update.sig" dist/
  echo "Для роутеров последней останется $old"
}
trap 'rm -r "$T"' EXIT

if ! (cd vendor 2> /dev/null && sha256sum --quiet -c ../vendor.sha256 > /dev/null 2>&1); then
  [ ! -d vendor ] || die "файлы в vendor не совпадают с vendor.sha256. Если вы их обновили: (cd vendor && sha256sum ca.crt *.tgz *.gz) > vendor.sha256. Иначе уберите папку vendor, и она скачается заново"
  echo "Папки vendor нет, скачиваю файлы из выпуска $VENDOR_FROM"
  N=b315-toolbox-$VENDOR_FROM
  curl -fL --retry 3 --progress-bar -o "$T/v.tgz" "https://github.com/$REPO/releases/download/v$VENDOR_FROM/$N-linux.tar.gz"
  mkdir "$T/vendor"
  tar xzf "$T/v.tgz" -C "$T/vendor" --strip-components=2 "$N/files"
  tar xzf "$T/vendor/agh.tgz" -C "$T/vendor" ca.crt
  (cd "$T/vendor" && sha256sum --quiet -c "$OLDPWD/vendor.sha256") || die "скачанные файлы повреждены"
  mv "$T/vendor" vendor
fi

echo "Проверка"
junk() { sed -n '/^junk() {/,/^junkkb/p' "$1"; }
[ -n "$(junk router/install.sh)" ] && [ "$(junk router/install.sh)" = "$(junk router/scripts/move.sh)" ] || die "функция junk в install.sh и move.sh разная"
for f in router/scripts/*.sh router/install.sh router/web/api.cgi; do sh -n "$f"; done
D=$(grep -oE ' id="[^"]+"' router/web/index.html | sort | uniq -d); [ -z "$D" ] || { echo "Повторяются id на странице:$D"; exit 1; }
# английская страница и словарь установщика; строка без перевода останавливает сборку
mkdir -p "$T/base" dist
python3 tools/i18n.py build "$T/base/en.html" installer/en.json
# a syntax error leaves the whole page blank
if command -v node > /dev/null; then
  for f in router/web/index.html "$T/base/en.html"; do
    sed -n '/<script>/,/<\/script>/p' "$f" | sed 's/.*<script>//; s/<\/script>.*//' > "$T/page.js"
    [ -s "$T/page.js" ] && node --check "$T/page.js" || { echo "Ошибка в скрипте страницы ${f##*/}"; exit 1; }
  done
else echo "Нет node: скрипт страницы не проверен"; fi
cp router/scripts/*.sh router/web/index.html router/web/api.cgi router/web/stock-link.js vendor/ca.crt "$T/base/"
cp CHANGELOG.md "$T/base/changelog.txt"; cp CHANGELOG.en.md "$T/base/changelog.en.txt"
[ "$(grep '^## ' CHANGELOG.md)" = "$(grep '^## ' CHANGELOG.en.md)" ] || { echo "В CHANGELOG.md и CHANGELOG.en.md разные версии"; exit 1; }
grep -q "^## $V\$" CHANGELOG.md || { [ $PUBLISH = 0 ] || die "в CHANGELOG.md нет раздела «## $V»"; echo "В CHANGELOG.md нет раздела «## $V»"; }
# программы, которые страница скачивает из выпуска PARTS, должны совпадать с vendor
PARTS=$(head -n 1 b315ctl/parts.txt)
sed 1d b315ctl/parts.txt | while read -r _ f h n _; do
  [ "$(sha256sum < "vendor/$f")" = "$h  -" ] && [ "$(wc -c < "vendor/$f")" = "$n" ] || { echo "vendor/$f не совпадает с b315ctl/parts.txt: обновите там суммы и номер выпуска"; exit 1; }
done
(cd b315ctl && go vet . && go test . && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o "$T/base/b315ctl" .)
tar --owner=0 --group=0 --numeric-owner --sort=name -C "$T" -cf - base | gzip -9n > installer/base.tgz
cp router/install.sh installer/install.sh
# для кнопки «Обновить» на странице: тот же набор плюс install.sh
cp router/install.sh "$T/install.sh"
tar --owner=0 --group=0 --numeric-owner --sort=name -C "$T" -cf - base install.sh | gzip -9n > dist/b315-router.tgz
(cd installer && go vet . && go test .)

echo "Сборка $V"
N=b315-toolbox-$V; P=dist/$N
[ ! -d "$P" ] || rm -r "$P"
mkdir -p "$P/files" "$P/firmware"
# BOM: старый Блокнот Windows без него показывает кракозябры
printf '\xef\xbb\xbf%s\r\n%s\r\n' "Сюда кладут прошивки для роутера с заводской прошивкой, см. README.md в папке выше." "Put the firmware for a stock router here, see README.en.md in the folder above." > "$P/firmware/README.txt"
cp vendor/agh.tgz vendor/usb.tgz vendor/entware.tgz vendor/xray.gz vendor/sing-box.gz "$P/files/"
cp README.md README.en.md LICENSE THIRD-PARTY.md "$P/"
for t in linux/amd64/b315-setup-linux linux/arm64/b315-setup-linux-arm64 windows/amd64/b315-setup.exe; do
  IFS=/ read -r os arch name <<< "$t"
  (cd installer && CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$V" -o "../$P/$name" .)
done
BAD=$(find "$P" | LC_ALL=C grep -a '[^ -~]' || true)
[ -z "$BAD" ] || die "имена файлов в архиве только латиницей: $BAD"
cd dist
tar --owner=0 --group=0 -czf "$N-linux.tar.gz" --exclude='*.exe' "$N"
python3 - "$N" <<'PY'
import os, sys, zipfile
n = sys.argv[1]
with zipfile.ZipFile(n + "-windows.zip", "w", zipfile.ZIP_DEFLATED) as z:
    for d, _, fs in os.walk(n):
        for f in sorted(fs):
            if "linux" not in f:
                z.write(os.path.join(d, f))
PY
sha256sum "$N-linux.tar.gz" "$N-windows.zip" | tee SHA256SUMS
cd ..
[ "$(cat VERSION)" = "$V" ] || echo "$V" > VERSION
if [ $ONLY = 1 ]; then keep_update; elif [ -f "$KEY" ]; then sign_update ""; fi
echo "Готово: dist/$N-linux.tar.gz и dist/$N-windows.zip"
[ $PUBLISH = 1 ] || exit 0

echo; echo "Войдёт в выпуск $V:"
git status --short
git log --oneline "$(git describe --tags --abbrev=0 2> /dev/null || git rev-list --max-parents=0 HEAD)..HEAD"
read -r -p "Что изменилось (одной строкой): " NOTES
[ -n "$NOTES" ] || die "без описания не публикую"
read -r -p "Отправить на GitHub и выпустить $V? (да/нет): " a
[ "$a" = да ] || { echo "Не опубликовано, архивы остались в dist/"; exit 0; }
[ $ONLY = 1 ] || sign_update "$NOTES"
git add -A
git diff --cached --quiet || git commit -q -m "$V: $NOTES"
git push -q origin main
ROUTER=(dist/b315-router.tgz); [ $ONLY = 0 ] || ROUTER=()
EXTRA=(); [ "$PARTS" != "$V" ] || EXTRA=(vendor/agh.tgz vendor/usb.tgz vendor/entware.tgz vendor/xray.gz vendor/sing-box.gz)
gh release create "v$V" "dist/$N-linux.tar.gz" "dist/$N-windows.zip" dist/SHA256SUMS \
  "${ROUTER[@]}" dist/update.json dist/update.sig "${EXTRA[@]}" \
  --repo "$REPO" --target "$(git rev-parse HEAD)" --title "$V" --notes "$(section CHANGELOG.md; echo; echo '**English**'; echo; section CHANGELOG.en.md)"
