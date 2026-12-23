#!/bin/bash
# Сборка архивов для Linux и Windows в dist/. Крупные чужие программы берутся из папки vendor/ (см. docs/BUILD.md).
set -e
cd "$(dirname "$0")/.."
V=$(cat VERSION); T=$(mktemp -d)
trap 'rm -r "$T"' EXIT
mkdir -p "$T/base" dist
for f in router/scripts/*.sh router/install.sh; do sh -n "$f"; done
cp router/scripts/*.sh router/web/index.html router/web/api.cgi vendor/ca.crt "$T/base/"
(cd b315ctl && go vet . && CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags "-s -w" -o "$T/base/b315ctl" .)
TAR=(tar --owner=0 --group=0 --numeric-owner --sort=name)
"${TAR[@]}" -C "$T" -cf - base | gzip -9n > installer/base.tgz
cp router/install.sh installer/install.sh
P=dist/b315-toolbox-$V; mkdir -p "$P/files" "$P/firmware"
echo "Сюда кладут прошивки для роутера с заводской прошивкой, см. README.md" > "$P/firmware/ПРОЧТИ.txt"
cp vendor/agh.tgz vendor/usb.tgz vendor/xray.gz vendor/sing-box.gz "$P/files/"
cp README.md LICENSE THIRD-PARTY.md "$P/"
cd installer; go vet .; go test -run "Bridge|Unlock" . > /dev/null
for t in linux/amd64/b315-setup-linux linux/arm64/b315-setup-linux-arm64 windows/amd64/b315-setup.exe; do
  IFS=/ read -r os arch name <<< "$t"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$V" -o "../$P/$name" .
done
cd ../dist; N=b315-toolbox-$V
tar -czf "$N-linux.tar.gz" --exclude='*.exe' "$N"
python3 - "$N" <<'P'
import sys,zipfile,os
n=sys.argv[1]
with zipfile.ZipFile(n+"-windows.zip","w",zipfile.ZIP_DEFLATED) as z:
    for d,_,fs in os.walk(n):
        for f in sorted(fs):
            if "linux" not in f: z.write(os.path.join(d,f))
P
sha256sum "$N-linux.tar.gz" "$N-windows.zip" | tee SHA256SUMS
