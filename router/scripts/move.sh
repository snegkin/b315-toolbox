#!/system/bin/busybox sh
# Places of large programs on B315s-22: the internal memory (int) or a USB drive (sda1).
#   space                        free space, places and sizes in KB: INT free | USB dev free | AT name place size
#   entware int|DEV|"" [ARCHIVE] put Entware there: moved with all packages or unpacked from ARCHIVE
#   core xray|sing-box int|DEV   move a VPN core
#   job entware|xray|sing-box int|DEV   the same from the page; /var/move: job, result, error
# The source is removed only after the copy is checked.
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
for a in awk cat chmod cut dd du find grep head ls mkdir mv rm sha256sum tail tar gzip wc; do eval "$a() { $BB $a \"\$@\"; }"; done
R=/var/move
I=/online/entware
E=/online/b315/ew
A=/data/entware.sh
RES=8192 # KB that stay free
new=""; arc=""
free() { $BB df -k $1 | tail -n 1 | awk '{print $(NF-2)}'; }
size() { ls -l $1 | awk '{print int($5 / 1024)}'; } # not wc: it reads the whole file, 7 s
used() { du -sk $1 | awk '{print $1}'; }
fail() {
  [ -f /var/entware/hold ] && $A umount
  [ -n "$new" ] && rm -rf "$new"
  [ -n "$arc" ] && rm -f $arc
  rm -f /var/entware/hold; echo "ERR $1"; exit 1
}
drive() { # the folder of a drive that is ready for writing
  d=/mnt/usb/$1; [ -n "$1" ] && grep -q " $d .*rw" /proc/mounts || fail "Флешка не найдена или только для чтения"
}
# The mark of a finished internal copy is outside of it, $I.ok: inside it would be copied before the rest.
names() { ( cd $1 && find . ! -path './lost+found*' ! -name '.fuse_hidden*' ! -name .b315-ok | $BB sort | sha256sum ); }
sums() { ( cd $1 && find . -type f ! -path './lost+found*' ! -name '.fuse_hidden*' ! -name .b315-ok -print0 | $BB xargs -0 $BB sha256sum | $BB sort | sha256sum ); }
copy() { # everything from $1 to $2
  ( cd $1 && tar c -f - $($BB ls -A | grep -vxF lost+found) ) | tar x -C $2 -f - && sync && [ "$(names $1)" = "$(names $2)" ] && [ "$(sums $1)" = "$(sums $2)" ]
}
image() { ls /mnt/usb/*/b315/entware.img 2>/dev/null | head -n 1; }
space() {
  echo "INT $(free /online)"
  for d in /mnt/usb/*; do
    [ -d $d ] && grep -q " $d .*rw" /proc/mounts || continue
    echo "USB ${d##*/} $(free $d)"
    for n in xray sing-box; do [ -f $d/b315/$n ] && echo "AT $n ${d##*/} $(size $d/b315/$n)"; done
    if [ -f $d/b315/entware.img ]; then
      s=0; [ "$(cat /var/entware/disk 2>/dev/null)" = $d ] && s=$($BB df -k /opt | tail -n 1 | awk '{print $(NF-3)}')
      echo "AT entware ${d##*/} $s"
    fi
  done
  for n in xray sing-box; do [ -f /online/b315/$n ] && echo "AT $n int $(size /online/b315/$n)"; done
  if [ -f $I.ok ]; then
    [ -n "$(find $R/size -mmin -5 2>/dev/null)" ] || used $I > $R/size
    echo "AT entware int $(cat $R/size)"
  fi
}
entware() {
  arc=$2; $BB mkdir -p /var/entware; echo $$ > /var/entware/hold; $A halt; rm -f $R/size
  i=$(image); cur=""; [ -n "$i" ] && cur=usb; [ -f $I.ok ] && cur=int
  [ "$cur" = int ] || rm -rf $I # leftovers of an interrupted move
  w=${1:-${cur:-int}}
  [ -n "$cur$arc" ] || fail "Entware не установлен"
  if [ $w = int ]; then
    if [ "$cur" != int ]; then
      mkdir -p $I; new=$I
      if [ -n "$cur" ]; then
        $A mount; [ -f /opt/etc/.b315-ok ] || fail "Не удалось открыть Entware на флешке. $(cat /var/entware/error)"
        s=$(used /opt); [ "$(free /online)" -gt $((s + RES)) ] || fail "Entware с пакетами занимает $((s / 1024)) МБ, во внутренней памяти столько нет"
        copy /opt $I || fail "Не удалось перенести Entware"
        $A umount
      else gzip -dc $arc | tar x -C $I -f - || fail "Не удалось распаковать Entware"; fi
      sync; : > $I.ok; sync; new=""
      [ -n "$cur" ] && rm -f "$i"
    fi
  elif [ "$cur" = usb ]; then
    [ $w = usb ] || [ "$i" = /mnt/usb/$w/b315/entware.img ] || fail "С флешки на флешку сразу перенести нельзя, сначала перенесите во внутреннюю память"
    # an image without a system is what an interrupted installation of 1.3 leaves
    $A mount || fail "$(cat /var/entware/error)"
    if [ ! -f /opt/etc/.b315-ok ]; then
      [ -n "$arc" ] && gzip -dc $arc | tar x -C /opt -f - || fail "Не удалось распаковать Entware"
      : > /opt/etc/.b315-ok
    fi
    $A umount
  else
    [ -z "$i" ] || fail "На флешке уже есть другой Entware. Удалите с неё b315/entware.img и повторите"
    drive $w
    # NTFS keeps the empty part of the file free, FAT and exFAT take it at once
    z=512; [ "$(dd if=/dev/block/$w bs=1 skip=3 count=4 2>/dev/null)" = NTFS ] && z=2048
    [ "$(free $d)" -gt $(((z + 100) * 1024)) ] || z=512
    [ "$(free $d)" -gt 626688 ] || fail "На флешке нужно 612 МБ свободного места"
    [ "$cur" != int ] || [ $(($(used $I) + RES)) -lt $((z * 1000)) ] || fail "Entware с пакетами не помещается на флешку"
    mkdir -p $d/b315; new=$d/b315/entware.img.new; rm -f $new
    dd if=/dev/zero of=$new bs=1 count=0 seek=${z}M 2>/dev/null && $E/mke2fs -q -F -t ext4 -O ^has_journal,^metadata_csum,^64bit -m 0 -N $((z * 80)) $new > /dev/null 2>&1 || fail "Не удалось создать файл на флешке"
    EW=usb N=entware.img.new $A mount || fail "$(cat /var/entware/error)"
    if [ "$cur" = int ]; then copy $I /opt || fail "Не удалось перенести Entware"
    else gzip -dc $arc | tar x -C /opt -f - || fail "Не удалось распаковать Entware"; fi
    : > /opt/etc/.b315-ok; $A umount
    mv $new $d/b315/entware.img || fail "Не удалось сохранить файл на флешке"
    new=""; sync
    [ "$cur" = int ] && { rm $I.ok; rm -rf $I; }
  fi
  [ -n "$arc" ] && rm -f $arc
  rm -f /var/entware/hold $R/size; sync
}
core() {
  if [ $2 = int ]; then to=/online/b315; else drive $2; to=$d/b315; fi
  from=""; for f in /online/b315/$1 /mnt/usb/*/b315/$1; do [ -z "$from" ] && [ -f $f ] && from=$f; done
  [ -n "$from" ] || fail "$1 не установлен"
  [ $from != $to/$1 ] || return 0
  s=$(size $from)
  [ "$(free ${to%/b315})" -gt $((s + RES)) ] || fail "Мало места: нужно $(((s + RES) / 1024)) МБ"
  mkdir -p $to; new=$to/$1.new; cat $from > $new || fail "Не удалось скопировать $1"
  sync
  # the drive is writable from the LAN: only what was installed is taken from it
  h=$(sha256sum $new | cut -d' ' -f1); [ ${#h} = 64 ] && grep -q "^$h" /data/webui/vpn/cores.sum || fail "Файл $1 изменён или повреждён"
  chmod 755 $new 2>/dev/null; mv $new $to/$1 || fail "Не удалось сохранить $1"
  new=""; p=$($BB pidof $1); [ -n "$p" ] && /data/vpn.sh stop
  for f in /online/b315/$1 /mnt/usb/*/b315/$1; do [ -f $f ] && [ $f != $to/$1 ] && rm $f; done
  sync; [ -n "$p" ] && /data/vpn.sh apply
  return 0
}
$BB mkdir -p $R
case "$1" in
  space) space ;;
  entware) entware "$2" "$3"; echo OK ;;
  core) core "$2" "$3"; echo OK ;;
  job)
    echo "$$ $2 $3" > $R/job; rm -f $R/result $R/error
    /data/usb_share.sh mount > /dev/null 2>&1
    case $2 in entware) c=entware; o="" ;; *) c=core; o=$2 ;; esac
    if r=$(/data/move.sh $c $o $3 2>/dev/null); then echo ok > $R/result
    else echo "$r" | $BB sed -n 's/^ERR //p' > $R/error; echo fail > $R/result; fi
    [ $2 = entware ] && $A apply
    # keep the drive mounted only if something works from it
    [ "$(cat /data/webui/usb 2>/dev/null)" = 1 ] || /data/usb_share.sh apply > /dev/null 2>&1
    rm -f $R/job ;;
esac
