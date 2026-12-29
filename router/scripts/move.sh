#!/system/bin/busybox sh
# Places of large programs on B315s-22: the internal memory (int) or a USB drive (sda1).
#   space                        free space, places and sizes in KB: INT free | USB dev free | SIZE place total | AT name place size | JUNK size
#                                (installers count the fields of INT and USB: do not add any there)
#   junk                         firmware images left in the memory, one path a line
#   entware int|DEV|"" [ARCHIVE] put Entware there: moved with all packages or unpacked from ARCHIVE
#   core xray|sing-box int|DEV   move a VPN core
#   add agh|usb|entware|xray|sing-box int|DEV   download from the GitHub release and install
#   del agh|usb|entware|xray|sing-box           remove with its data
#   del junk                                    remove those firmware images
#   format sda                                  erase the whole drive, one FAT32 partition
#   job NAME int|DEV [add] | job NAME - del|format     any of these from the page; /var/move: job, result, error, pct
# The source is removed only after the copy is checked.
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
for a in awk cat chmod cut dd du find grep head ls mkdir mv rm sha256sum tail tar gzip wc; do eval "$a() { $BB $a \"\$@\"; }"; done
R=/var/move
I=/online/entware
E=/online/b315/ew
A=/data/entware.sh
L=/online/b315
D=/data/webui
CTL=$L/b315ctl
export SSL_CERT_FILE=$L/ca.crt
SYSB=${SYSB:-/sys/block}; DEVB=${DEVB:-/dev/block}
RES=8192 # KB that stay free
new=""; arc=""
free() { $BB df -k $1 | tail -n 1 | awk '{print $(NF-2)}'; }
total() { $BB df -k $1 | tail -n 1 | awk '{print $(NF-4)}'; }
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
cached() { # NAME FOLDER: du is slow, keep its answer
  [ -n "$(find $R/size.$1 -mmin -60 2>/dev/null)" ] || used $2 > $R/size.$1
  echo "AT $1 int $(cat $R/size.$1)"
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
space() {
  echo "INT $(free /online)"; echo "SIZE int $(total /online)"
  j=$(junkkb); [ "$j" = 0 ] || echo "JUNK $j"
  for d in /mnt/usb/*; do
    [ -d $d ] && grep -q " $d .*rw" /proc/mounts || continue
    echo "USB ${d##*/} $(free $d)"; echo "SIZE ${d##*/} $(total $d)"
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
  elif [ -x $E/fuse2fs ] && [ -z "$(image)" ]; then echo "AT entware none 0" # its drive is not here
  fi
  [ -x /online/agh/AdGuardHome ] && cached agh /online/agh
  [ -x /online/opt/sbin/smbd ] && cached usb /online/opt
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
get() { # NAME FILE: prints the SHA-256 of the file
  g=$($CTL part get $1 $2 $R/pct 2>/dev/null); rm -f $R/pct
  case "$g" in "OK "*) echo "${g#OK }" ;; "ERR "*) fail "${g#ERR }" ;; *) fail "Загрузка не сработала" ;; esac
}
room() { [ "$(free $1)" -gt $(($2 + RES)) ] || fail "Мало места: нужно $((($2 + RES + 1023) / 1024)) МБ, свободно $(($(free $1) / 1024)) МБ"; }
default() { [ -f $D/$1 ] || echo 0 > $D/$1; }
add() {
  set -- $1 $2 $($CTL part size $1); [ -n "$4" ] || fail "Неизвестная программа"
  case $1 in
    xray|sing-box)
      for f in $L/$1 /mnt/usb/*/b315/$1; do [ -f $f ] && fail "$1 уже установлен"; done
      if [ $2 = int ]; then to=$L; room /online $4; else drive $2; to=$d/b315; room $d $4; mkdir -p $to; fi
      new=$to/$1.new; h=$(get $1 $new) || { echo "$h"; exit 1; }
      sync; chmod 755 $new 2>/dev/null; mkdir -p $D/vpn; chmod 700 $D/vpn
      grep -qs "^$h" $D/vpn/cores.sum || echo "$h" >> $D/vpn/cores.sum
      mv $new $to/$1 || fail "Не удалось сохранить $1"
      new=""; rm -f /var/vpn/sum.ok; sync; /data/vpn.sh apply ;;
    agh|usb)
      t=/online/agh; x=$t/AdGuardHome; [ $1 = usb ] && t=/online/opt && x=$t/sbin/smbd
      [ -x $x ] && fail "Уже установлено"
      new=$t.new; rm -rf $new; room /online $(($3 + $4)); mkdir -p $new
      arc=$L/part.tgz; h=$(get $1 $arc) || { echo "$h"; exit 1; }
      gzip -dc $arc | tar x -C $new -f - && [ -s $new${x#$t} ] || fail "Не удалось распаковать"
      rm -f $arc; arc=""; chmod 755 $new${x#$t}; [ $1 = agh ] && chmod 700 $new
      rm -rf $t; mv $new $t || fail "Не удалось сохранить"
      new=""; rm -f $R/size.$1; default $1; sync
      [ $1 = usb ] && /data/usb_share.sh apply > /dev/null 2>&1 ;;
    entware)
      [ -x $E/fuse2fs ] && { [ -f $I.ok ] || [ -n "$(image)" ]; } && fail "Entware уже установлен"
      [ ! -d /online/opt ] || [ -f /online/opt/.obt ] || fail "Сначала обновите поддержку USB-дисков установщиком"
      z=$(($3 + $4)); [ $2 = int ] && z=$((z + 13000)) || drive $2
      room /online $z; arc=$L/part.tgz; h=$(get $1 $arc) || { echo "$h"; exit 1; }
      gzip -dc $arc | tar x -C $L -f - || fail "Не удалось распаковать"
      rm -f $arc; arc=""; chmod 755 $E/fuse2fs $E/mke2fs $E/e2fsck
      # without the tools the page shows Entware as not installed
      ( entware "$2" $E/root.tgz ) || { rm -rf $E; exit 1; }
      default entware ;;
  esac
}
del() {
  case $1 in
    xray|sing-box)
      eval "$($CTL shell)"
      [ "$ON" = 1 ] && [ "$CORE" = $1 ] && fail "VPN сейчас работает на $1. Выключите VPN или выберите другую программу"
      [ -n "$($BB pidof $1)" ] && fail "Идёт проверка серверов, повторите через минуту"
      for f in $L/$1 /mnt/usb/*/b315/$1; do [ -f $f ] && rm $f; done
      rm -f /var/vpn/sum.ok ;;
    agh)
      echo 0 > $D/agh; /data/extras.sh agh > /dev/null 2>&1
      [ -z "$($BB pidof AdGuardHome)" ] || fail "AdGuard Home не остановился, повторите"
      rm -rf /online/agh; rm -f $R/size.agh ;;
    usb)
      # NTFS and exFAT drives open only with these files
      u=$(space | awk '$1=="AT" && $3!="int" {print $2}' | $BB tr '\n' ' ')
      [ -z "$u" ] || fail "На флешке стоит: ${u% }. Сначала перенесите во внутреннюю память или удалите"
      echo 0 > $D/usb
      for m in /mnt/usb/*; do [ -d $m ] && { /data/usb_share.sh eject ${m##*/} > /dev/null 2>&1 || fail "Флешка занята, извлеките её и повторите"; }; done
      /data/usb_share.sh apply > /dev/null 2>&1
      [ -L /obt ] && rm /obt; [ "$($BB readlink /opt)" = /online/opt ] && rm /opt
      rm -rf /online/opt; rm -f $R/size.usb ;;
    entware)
      echo 0 > $D/entware; $BB mkdir -p /var/entware; echo $$ > /var/entware/hold; $A halt
      $BB grep -q ' /opt ' /proc/mounts && fail "Entware не остановился, повторите"
      rm -f $I.ok; rm -rf $I $E
      for f in /mnt/usb/*/b315/entware.img /mnt/usb/*/b315/entware.img.new; do [ -f $f ] && rm $f; done
      rm -f /var/entware/hold $R/size ;;
    junk)
      junk > $R/junk; [ -s $R/junk ] || fail "Остатков перепрошивки нет"
      # an upgrade may be running: without a SIM the clock says 1970, so files "from the future" are old ones
      : > $R/now; ls -l /proc/[0-9]*/fd > $R/fds 2>/dev/null
      while read -r f; do
        grep -qF -- "-> $f" $R/fds || [ -n "$(find "$f" -mmin -60 ! -newer $R/now)" ] && fail "Похоже, идёт обновление прошивки: файл $f открыт или записан меньше часа назад"
      done < $R/junk
      while read -r f; do rm -f "$f"; done < $R/junk
      rm -f $R/now $R/fds $R/junk; [ -z "$(junk)" ] || fail "Файлы не удалились" ;;
    *) fail "Неизвестная программа" ;;
  esac
  sync
}
format() {
  n=$1; case "$n" in sd[a-z]) ;; *) fail "Неизвестная флешка" ;; esac
  # only what is plugged into USB
  case "$($BB readlink -f $SYSB/$n 2>/dev/null)" in */usb[0-9]*/*) ;; *) fail "Флешка не найдена" ;; esac
  [ "$(cat $SYSB/$n/ro)" = 0 ] || fail "Флешка защищена от записи"
  [ "$(cat $SYSB/$n/queue/logical_block_size)" = 512 ] || fail "Такой диск не поддерживается, отформатируйте его на компьютере"
  for m in /mnt/usb/$n*; do [ -d $m ] && { /data/usb_share.sh eject ${m##*/} > /dev/null 2>&1 || fail "Флешка занята. Выньте её, вставьте снова и повторите"; }; done
  # the firmware mounts FAT partitions itself
  awk -v n=$n '{k=split($1,a,"/"); if(a[k] ~ "^" n "[0-9]*$") print $2}' /proc/mounts | while read -r m; do $BB umount "$m"; done
  g=$($CTL format $DEVB/$n $R/pct 2>/dev/null); rm -f $R/pct
  case "$g" in OK) ;; "ERR "*) fail "${g#ERR }" ;; *) fail "Форматирование прервалось, повторите" ;; esac
  for i in 1 2 3 4 5 6; do
    $BB sleep 2; /data/usb_share.sh mount > /dev/null 2>&1
    grep -q " /mnt/usb/${n}1 .*rw" /proc/mounts && return
  done
  fail "Флешка отформатирована, но не подключилась. Выньте её и вставьте снова"
}
$BB mkdir -p $R
case "$1" in
  space) space ;;
  junk) junk ;;
  entware) entware "$2" "$3"; echo OK ;;
  core) core "$2" "$3"; echo OK ;;
  add) add "$2" "$3"; echo OK ;;
  del) del "$2"; echo OK ;;
  format) format "$2"; echo OK ;;
  job)
    echo "$$ $2 $3 $4" > $R/job; rm -f $R/result $R/error $R/pct
    [ "$4" = format ] || /data/usb_share.sh mount > /dev/null 2>&1
    case $2 in entware) c=entware; o="" ;; *) c=core; o=$2 ;; esac
    case $4 in add|del|format) c=$4; o=$2 ;; esac
    if r=$(/data/move.sh $c $o $3 2>/dev/null); then echo ok $4 > $R/result
    else echo "$r" | $BB sed -n 's/^ERR //p' > $R/error; echo fail $4 > $R/result; fi
    [ $2 = entware ] && $A apply
    # keep the drive mounted only if something works from it
    [ "$4" = format ] || [ "$(cat /data/webui/usb 2>/dev/null)" = 1 ] || /data/usb_share.sh apply > /dev/null 2>&1
    rm -f $R/job ;;
esac
