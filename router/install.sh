#!/system/bin/busybox sh
# Runs on the router, started by the installer from /online/b315up.
#   check | base VERSION | agh | usb | core NAME | junk | finish | remove [all]
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
for a in awk sed grep tr head cut cp cat rm mv mkdir rmdir sleep sync chmod tar gzip df tail ls sha256sum pgrep wc; do eval "$a() { $BB $a \"\$@\"; }"; done
UP=/online/b315up
W=/app/webroot
H=$W/httpd_root
O=/online/b315/orig
MJ=$W/WebApp/common/js/main.js.gz
SCRIPTS="dhcp_static router_access firewall_web extras usb_share vpn entware monitor move update"
die() { echo "ERR $1"; exit 1; }
rw() { mount -o remount,rw $1 || die "Раздел $1 не открылся для записи"; }
ro() { sync; mount -o remount,ro $1; }
free() { $BB df -k $1 | tail -n 1 | awk '{print $(NF-2)}'; }
killf() { for p in $(pgrep -f "$1"); do [ "$p" != $$ ] && kill $p; done; }
line() { # script name -> autostart line
  case $1 in
    move|update) ;; # not a service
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
  for s in firewall_web extras usb_share vpn entware monitor; do ( /data/$s.sh watch < /dev/null > /dev/null 2>&1 & ); done
  ( /data/dhcp_static.sh < /dev/null > /dev/null 2>&1 & )
}
# Firmware images left in the memory, by an upgrade or by hand: any folder and name, known by the signature inside.
# The same function is in install.sh and move.sh, build.sh compares them.
junk() {
  $BB find /online /data -xdev -type f -size +1000k ! -path '/online/b315/*' ! -path '/online/b315up/*' ! -path '/online/opt/*' ! -path '/online/entware/*' ! -path '/online/agh/*' 2>/dev/null | while read -r f; do
    case "$f" in /online/*/*) ;; /online/firmware*.bin) echo "$f"; continue ;; esac # the names of the stock updater
    [ "$($BB dd if="$f" bs=1 skip=92 count=4 2>/dev/null | $BB od -A n -t x1 | $BB tr -d ' \n')" = 55aa5aa5 ] && echo "$f"
  done
}
junkkb() { junk | while read -r f; do ls -l "$f"; done | awk '{s+=$5} END{print int(s / 1024)}'; }
case "$1" in
check)
  [ -d $W ] && [ -f $W/webui_init.sh ] && grep -q 'httpd -p 5080' $W/webui_init.sh || die "Нужна модифицированная прошивка rust3028: на этом роутере нет веб-сервера на порту 5080"
  m=$($BB timeout -t 8 atc ATI 2>/dev/null | tr -d '\r' | sed -n 's/^Model: *//p')
  echo "MODEL $m"
  echo "FREE $(free /online) $(free /data) $(free $W)"
  echo "VER $(cat /online/b315/version 2>/dev/null)"
  echo "HAVE$([ -x /online/agh/AdGuardHome ] && echo ' agh')$([ -x /online/opt/sbin/smbd ] && echo ' usb')$([ -x /online/b315/ew/fuse2fs ] && echo ' entware')"
  [ -f /online/opt/.obt ] && echo "OBT 1"
  j=$(junkkb); [ "$j" = 0 ] || echo "JUNK $j"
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
  # present since 1.4.6, a rollback to an older version comes without them
  for f in changelog.txt changelog.en.txt en.html; do rm -f $H/$f; [ -s $B/$f ] || continue; cp $B/$f $H/$f && chmod 644 $H/$f || { ro $W; die "Не удалось записать страницу"; }; done
  chmod 644 $H/index.html; chmod 755 $H/cgi-bin/api.cgi
  cp $W/webui_init.sh $UP/init
  [ -n "$(tail -c 1 $UP/init)" ] && echo >> $UP/init
  for s in $SCRIPTS; do [ -z "$(line $s)" ] || grep -qF "/data/$s.sh" $UP/init || line $s >> $UP/init; done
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
space) # places and free space, for the questions of the installer
  [ -x /online/opt/bin/ntfs-3g ] && /data/usb_share.sh mount > /dev/null 2>&1
  /data/move.sh space; echo OK ;;
entware) # [int | sda1]: the place. If Entware already is in another one, it is moved with all packages
  [ ! -d /online/opt ] || [ -f /online/opt/.obt ] || die "Сначала обновите поддержку USB-дисков"
  E=/online/b315/ew; /data/entware.sh halt; mkdir -p /online/b315
  gzip -dc $UP/entware.tgz | tar x -C /online/b315 -f - || die "Не хватило места для Entware"
  rm -f $UP/entware.tgz; chmod 755 $E/fuse2fs $E/mke2fs $E/e2fsck
  [ -x /online/opt/bin/ntfs-3g ] && /data/usb_share.sh mount > /dev/null 2>&1
  /data/move.sh entware "$2" $E/root.tgz || exit 1
  [ -f /data/webui/entware ] || echo 0 > /data/webui/entware
  [ "$(cat /data/webui/entware)" = 1 ] && ( /data/entware.sh apply < /dev/null > /dev/null 2>&1 & )
  sync ;;
place) # where a VPN core $3 of $2 KB fits; $4: the chosen place, int or sda1
  case "$4" in ""|int) ;; *)
    d=/mnt/usb/$4; /data/usb_share.sh mount > /dev/null 2>&1
    grep -q " $d .*rw" /proc/mounts || die "Флешка не найдена"
    o=0; [ -f $d/b315/$3 ] && o=$(($(wc -c < $d/b315/$3) / 1024))
    [ $(($(free $d) + o)) -gt $(($2 + 8192)) ] || die "На флешке мало места"
    mkdir -p $d/b315; echo "DIR $d/b315"; exit 0 ;;
  esac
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
  [ "$4" = int ] && die "Во внутренней памяти мало места"
  [ -x /online/opt/sbin/smbd ] || die "В памяти роутера мало места. Сначала установите поддержку USB-дисков"
  /data/usb_share.sh mount > /dev/null 2>&1
  for d in /mnt/usb/*; do
    [ -d $d ] && grep -q " $d .*rw" /proc/mounts || continue
    [ "$(free $d)" -gt $(($2 + 8192)) ] && mkdir -p $d/b315 && { echo "DIR $d/b315"; exit 0; }
  done
  die "Нужна USB-флешка (FAT32, exFAT или NTFS), вставленная в роутер, со свободными 100 МБ" ;;
core) # name dir sha256 [move]: the copy in the other place is removed
  [ "$(sha256sum "$3/$2.new" | cut -d' ' -f1)" = "$4" ] || { rm "$3/$2.new"; die "Файл $2 повреждён при передаче"; }
  for p in $($BB pidof $2); do kill $p; done; sleep 1
  mv "$3/$2.new" "$3/$2"; chmod 755 "$3/$2" 2>/dev/null
  mkdir -p /data/webui/vpn; chmod 700 /data/webui/vpn
  grep -qs "^$4" /data/webui/vpn/cores.sum || echo "$4" >> /data/webui/vpn/cores.sum
  if [ "$5" = move ]; then
    for f in /online/b315/$2 /mnt/usb/*/b315/$2; do [ -f "$f" ] && [ "$f" != "$3/$2" ] && rm "$f"; done
  fi
  rm -f /var/vpn/sum.ok; sync
  echo OK ;;
junk) # images left by a firmware upgrade; the page is installed by now
  /data/move.sh junk | sed "s/^/FILE /"; /data/move.sh del junk ;;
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
  # without our rules the separated Wi-Fi networks would open into the home one
  [ -s /data/webui/wifi_zone ] && echo "ids=$($BB cut -c1 /data/webui/wifi_zone | tr -d '\n')" | $O/../b315ctl modem wifioff > /dev/null 2>&1
  rm -f /data/webui/wifi_zone
  stopall
  for p in $($BB pidof AdGuardHome xray sing-box) $(pgrep -f '^/o[pb]t/sbin/smbd '); do kill $p; done
  rm -f /var/agh_ok /var/vpn/active; /data/firewall_web.sh apply > /dev/null 2>&1
  /data/usb_share.sh apply > /dev/null 2>&1
  # open telnet as the firmware does
  rm -f /data/webui/access
  rw $W; cat $O/webui_init.sh > $W/webui_init.sh
  rm -f $H/cgi-bin/api.cgi $H/index.html $H/en.html $H/changelog.txt $H/changelog.en.txt; [ -f $O/index.html ] && cp $O/index.html $H/index.html
  [ -s $O/main.js.gz ] && cat $O/main.js.gz > $MJ; ro $W
  [ -s $O/fix_ttl ] && { rw /system; cat $O/fix_ttl > /system/etc/fix_ttl; ro /system; }
  for s in $SCRIPTS; do rm -f /data/$s.sh; done
  rm -rf /online/agh /online/opt /online/b315 /online/entware /online/entware.ok $UP; for l in /opt /obt; do [ -L $l ] && rm $l; done
  [ "$2" = all ] && rm -rf /data/webui
  sync; echo OK ;;
*) die "Неизвестное действие" ;;
esac
