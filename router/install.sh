#!/system/bin/busybox sh
# Runs on the router, started by the installer from /online/b315up.
#   check | base VERSION | agh | usb | core NAME | finish | remove [all]
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
for a in awk sed grep tr head cut cp cat rm mv mkdir rmdir sleep sync chmod tar gzip df tail ls sha256sum pgrep wc; do eval "$a() { $BB $a \"\$@\"; }"; done
UP=/online/b315up
W=/app/webroot
H=$W/httpd_root
O=/online/b315/orig
MJ=$W/WebApp/common/js/main.js.gz
SCRIPTS="dhcp_static router_access firewall_web extras usb_share vpn entware"
die() { echo "ERR $1"; exit 1; }
rw() { mount -o remount,rw $1 || die "Раздел $1 не открылся для записи"; }
ro() { sync; mount -o remount,ro $1; }
free() { $BB df -k $1 | tail -n 1 | awk '{print $(NF-2)}'; }
killf() { for p in $(pgrep -f "$1"); do [ "$p" != $$ ] && kill $p; done; }
line() { # script name -> autostart line
  case $1 in
    dhcp_static) echo "[ -x /data/$1.sh ] && /data/$1.sh < /dev/null > /dev/null 2>&1 &" ;;
    router_access) echo "[ -x /data/$1.sh ] && /data/$1.sh boot < /dev/null > /dev/null 2>&1" ;;
    *) echo "[ -x /data/$1.sh ] && /data/$1.sh watch < /dev/null > /dev/null 2>&1 &" ;;
  esac
}
# link to the new page in the menu of the factory one: appended to its main.js, original kept in $O
stocklink() {
  [ -f $MJ ] || return
  gzip -dc $MJ > $UP/main.js && [ -s $UP/main.js ] || return
  if grep -q 'b315-toolbox: ' $UP/main.js; then sed '/b315-toolbox: /,$d' $UP/main.js > $UP/main.js2 && mv $UP/main.js2 $UP/main.js
  else cp $MJ $O/main.js.gz || return; fi
  { echo; cat $UP/base/stock-link.js; } >> $UP/main.js
  gzip -c $UP/main.js > $UP/main.js.gz && gzip -t $UP/main.js.gz || return
  cat $UP/main.js.gz > $MJ; chmod 644 $MJ
}
stopall() { for s in $SCRIPTS; do killf "^/system/bin/busybox sh /data/$s.sh"; done; sleep 1; }
startall() {
  for s in firewall_web extras usb_share vpn entware; do ( /data/$s.sh watch < /dev/null > /dev/null 2>&1 & ); done
  ( /data/dhcp_static.sh < /dev/null > /dev/null 2>&1 & )
}
case "$1" in
check)
  [ -d $W ] && [ -f $W/webui_init.sh ] && grep -q 'httpd -p 5080' $W/webui_init.sh || die "Нужна модифицированная прошивка rust3028: на этом роутере нет веб-сервера на порту 5080"
  m=$($BB timeout -t 8 atc ATI 2>/dev/null | tr -d '\r' | sed -n 's/^Model: *//p')
  echo "MODEL $m"
  echo "FREE $(free /online) $(free /data) $(free $W)"
  echo "VER $(cat /online/b315/version 2>/dev/null)"
  echo "HAVE$([ -x /online/agh/AdGuardHome ] && echo ' agh')$([ -x /online/opt/sbin/smbd ] && echo ' usb')$([ -x /online/b315/ew/fuse2fs ] && echo ' entware')"
  [ -f /online/opt/.obt ] && echo "OBT 1"
  echo "OK" ;;
base)
  B=$UP/base
  for s in $SCRIPTS; do [ -s $B/$s.sh ] || die "Архив неполный"; $BB sh -n $B/$s.sh || die "Повреждён $s.sh"; done
  [ -s $B/index.html ] && [ -s $B/api.cgi ] && [ -s $B/ca.crt ] || die "Архив неполный"
  chmod 755 $B/b315ctl; $B/b315ctl shell > /dev/null || die "b315ctl не запускается на этом роутере"
  stopall
  mkdir -p /online/b315 $O /data/webui; chmod 700 /online/b315 /data/webui
  # originals: once, before the first change
  [ -f $O/webui_init.sh ] || { if [ -f $W/webui_init.sh.orig ]; then cp $W/webui_init.sh.orig $O/webui_init.sh; else cp $W/webui_init.sh $O/webui_init.sh; fi; }
  if [ ! -f $O/done ]; then
    grep -q 'B315s-22' $H/index.html 2>/dev/null || { [ -f $H/index.html ] && cp $H/index.html $O/index.html; }
    [ -f /system/etc/fix_ttl ] && cp /system/etc/fix_ttl $O/fix_ttl
    : > $O/done
  fi
  mv $B/b315ctl /online/b315/b315ctl; mv $B/ca.crt /online/b315/ca.crt
  for s in $SCRIPTS; do cp $B/$s.sh /data/$s.sh.new && chmod 755 /data/$s.sh.new && mv /data/$s.sh.new /data/$s.sh || die "Нет места в /data"; done
  rw $W
  mkdir -p $H/cgi-bin
  cp $B/index.html $H/index.html && cp $B/api.cgi $H/cgi-bin/api.cgi || { ro $W; die "Не удалось записать страницу"; }
  chmod 644 $H/index.html; chmod 755 $H/cgi-bin/api.cgi
  cp $W/webui_init.sh $UP/init
  [ -n "$(tail -c 1 $UP/init)" ] && echo >> $UP/init
  for s in $SCRIPTS; do grep -qF "/data/$s.sh" $UP/init || line $s >> $UP/init; done
  $BB sh -n $UP/init && cat $UP/init > $W/webui_init.sh
  stocklink
  ro $W
  # the TTL patch of the firmware would override the page setting: move its value there
  t=$(cat /system/etc/fix_ttl 2>/dev/null | tr -cd '0-9')
  if [ -n "$t" ] && [ "$t" != 0 ]; then
    [ "$t" = 1 ] && t=64
    [ -f /data/webui/ttl ] || echo $t > /data/webui/ttl
    rw /system; echo 0 > /system/etc/fix_ttl; ro /system
  fi
  echo "$2" > /online/b315/version; sync
  startall
  echo OK ;;
agh)
  for p in $($BB pidof AdGuardHome); do kill $p; done
  mkdir -p /online/agh; chmod 700 /online/agh
  gzip -dc $UP/agh.tgz | tar x -C /online/agh -f - || die "Не хватило места для AdGuard"
  chmod 755 /online/agh/AdGuardHome
  [ -f /data/webui/agh ] || echo 0 > /data/webui/agh
  echo OK ;;
usb)
  for p in $(pgrep -f '^/o[pb]t/sbin/smbd '); do kill $p; done
  mkdir -p /online/opt; [ -L /opt ] && rm /opt
  gzip -dc $UP/usb.tgz | tar x -C /online/opt -f - || die "Не хватило места для поддержки дисков"
  [ -f /data/webui/usb ] || echo 0 > /data/webui/usb
  echo OK ;;
entware)
  [ -f /online/opt/.obt ] || die "Сначала установите поддержку USB-дисков"
  /data/entware.sh halt; mkdir -p /online/b315
  gzip -dc $UP/entware.tgz | tar x -C /online/b315 -f - || die "Не хватило места для Entware"
  E=/online/b315/ew; chmod 755 $E/fuse2fs $E/mke2fs $E/e2fsck
  /data/usb_share.sh mount > /dev/null 2>&1
  i=$(ls /mnt/usb/*/b315/entware.img 2>/dev/null | head -n 1)
  if [ -z "$i" ]; then
    for d in /mnt/usb/*; do
      [ -d $d ] && grep -q " $d .*rw" /proc/mounts || continue
      # NTFS keeps the empty part of the file free, FAT and exFAT take it at once
      z=512; [ "$($BB dd if=/dev/block/${d##*/} bs=1 skip=3 count=4 2>/dev/null)" = NTFS ] && z=2048
      [ "$(free $d)" -gt $(((z + 100) * 1024)) ] || { z=512; [ "$(free $d)" -gt 626688 ] || continue; }
      mkdir -p $d/b315; i=$d/b315/entware.img; break
    done
    [ -n "$i" ] || die "Нужна USB-флешка (FAT32, exFAT или NTFS), вставленная в роутер, со свободными 650 МБ"
    $BB dd if=/dev/zero of=$i.new bs=1 count=0 seek=${z}M 2>/dev/null && $E/mke2fs -q -F -t ext4 -O ^has_journal,^metadata_csum,^64bit -m 0 -N $((z * 80)) $i.new > /dev/null 2>&1 || { rm $i.new; die "Не удалось создать файл на флешке"; }
    mv $i.new $i
  fi
  /data/entware.sh mount || { /data/entware.sh umount; die "$(cat /var/entware/error)"; }
  if [ ! -f /opt/etc/.b315-ok ]; then
    gzip -dc $E/root.tgz | tar x -C /opt -f - && : > /opt/etc/.b315-ok || { /data/entware.sh umount; die "Не удалось распаковать Entware"; }
  fi
  rm -f $E/root.tgz
  /data/entware.sh umount
  [ -f /data/webui/entware ] || echo 0 > /data/webui/entware
  [ "$(cat /data/webui/entware)" = 1 ] && ( /data/entware.sh apply < /dev/null > /dev/null 2>&1 & )
  echo "IMG $i"; echo OK ;;
place) # where a VPN core $3 of $2 KB fits
  o=/online/b315/$3 # the copy in the internal memory is the one used: update it in place
  if [ -n "$3" ] && [ -f "$o" ]; then
    f=$(free /online); s=$(($(wc -c < $o) / 1024))
    if [ $f -gt $(($2 + 2048)) ]; then echo "DIR /online/b315"; exit 0; fi
    if [ $((f + s)) -gt $(($2 + 8192)) ]; then # no room for both: the old one goes first
      for p in $($BB pidof $3); do kill $p; done; sleep 1; rm -f $o; sync; echo "DIR /online/b315"; exit 0
    fi
    die "Во внутренней памяти мало места для обновления $3"
  fi
  if [ "$(free /online)" -gt $(($2 + 8192)) ]; then mkdir -p /online/b315; echo "DIR /online/b315"; exit 0; fi
  [ -x /online/opt/sbin/smbd ] || die "В памяти роутера мало места. Сначала установите поддержку USB-дисков"
  /data/usb_share.sh mount > /dev/null 2>&1
  for d in /mnt/usb/*; do
    [ -d $d ] && grep -q " $d .*rw" /proc/mounts || continue
    [ "$(free $d)" -gt $(($2 + 8192)) ] && mkdir -p $d/b315 && { echo "DIR $d/b315"; exit 0; }
  done
  die "Нужна USB-флешка (FAT32, exFAT или NTFS), вставленная в роутер, со свободными 100 МБ" ;;
core) # name dir sha256
  [ "$(sha256sum "$3/$2.new" | cut -d' ' -f1)" = "$4" ] || { rm "$3/$2.new"; die "Файл $2 повреждён при передаче"; }
  for p in $($BB pidof $2); do kill $p; done; sleep 1
  mv "$3/$2.new" "$3/$2"; chmod 755 "$3/$2" 2>/dev/null
  mkdir -p /data/webui/vpn; chmod 700 /data/webui/vpn
  grep -qs "^$4" /data/webui/vpn/cores.sum || echo "$4" >> /data/webui/vpn/cores.sum
  rm -f /var/vpn/sum.ok; sync
  echo OK ;;
finish)
  rm -rf $UP
  [ -x /data/usb_share.sh ] && /data/usb_share.sh apply > /dev/null 2>&1
  ip=$($BB ip addr show br0 | sed -n 's/^ *inet \([0-9.]*\).*/\1/p' | head -n 1)
  echo "URL http://$ip:5080"; echo OK ;;
remove)
  [ -f $O/webui_init.sh ] || die "Копия заводских файлов не найдена, удалять нечего"
  echo 0 > /data/webui/agh; echo 0 > /data/webui/usb; echo 0 > /data/webui/ttl; echo 1 > /data/webui/sip
  [ -x /data/vpn.sh ] && /data/vpn.sh stop
  [ -x /data/entware.sh ] && { echo 0 > /data/webui/entware; /data/entware.sh halt; }
  stopall
  for p in $($BB pidof AdGuardHome xray sing-box) $(pgrep -f '^/o[pb]t/sbin/smbd '); do kill $p; done
  rm -f /var/agh_ok /var/vpn/active; /data/firewall_web.sh apply > /dev/null 2>&1
  /data/usb_share.sh apply > /dev/null 2>&1
  # open telnet as the firmware does
  rm -f /data/webui/access
  rw $W; cat $O/webui_init.sh > $W/webui_init.sh
  rm -f $H/cgi-bin/api.cgi $H/index.html; [ -f $O/index.html ] && cp $O/index.html $H/index.html
  [ -s $O/main.js.gz ] && cat $O/main.js.gz > $MJ; ro $W
  [ -s $O/fix_ttl ] && { rw /system; cat $O/fix_ttl > /system/etc/fix_ttl; ro /system; }
  for s in $SCRIPTS; do rm -f /data/$s.sh; done
  rm -rf /online/agh /online/opt /online/b315 $UP; for l in /opt /obt; do [ -L $l ] && rm $l; done
  [ "$2" = all ] && rm -rf /data/webui
  sync; echo OK ;;
*) die "Неизвестное действие" ;;
esac
