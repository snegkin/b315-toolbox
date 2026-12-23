#!/system/bin/busybox sh
# Entware for B315s-22, mounted on /opt: either the folder /online/entware in the internal memory (bind)
# or the image file b315/entware.img on a USB drive (fuse2fs).
#   /data/webui/entware = 1    on
#   /var/entware/state: off | starting | on | nodisk | error ; error, job, log: texts for the page
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
D=/data/webui
R=/var/entware
T=/online/b315/ew
I=/online/entware
int() { [ -f $I.ok ] && [ "$EW" != usb ]; } # EW=usb: the installer moves it to the drive
on() { [ "$(cat $D/entware 2>/dev/null)" = 1 ]; }
state() { [ "$(cat $R/state 2>/dev/null)" = "$1" ] || echo $1 > $R/state; }
bad() { echo "$1" > $R/error; state error; return 1; }
up() { $BB grep -q ' /opt ' /proc/mounts; }
N=${N:-entware.img} # the installer fills entware.img.new
image() { for m in /mnt/usb/*; do [ -f $m/b315/$N ] && { echo $m; return; }; done; return 1; }
run() ( # a command inside Entware
  unset LD_LIBRARY_PATH LD_PRELOAD
  export PATH=/opt/bin:/opt/sbin:/system/bin:/system/xbin:/bin:/sbin HOME=/opt/root TMPDIR=/opt/tmp TERMINFO=/opt/share/terminfo
  cd /; umask 022; "$@"
)
services() { [ -x /opt/etc/init.d/rc.unslung ] && run $BB timeout -t 60 /opt/bin/sh /opt/etc/init.d/rc.unslung $1 < /dev/null >> $R/services 2>&1; }
wall() { /data/firewall_web.sh apply > /dev/null 2>&1; }
attach() { # mount the image
  up && return
  if int; then
    [ -L /opt ] && $BB rm /opt
    $BB mkdir -p /opt; $BB mount -o bind $I /opt; up || { bad "Не удалось подключить Entware"; return 1; }
    return 0
  fi
  m=$(image) || { state nodisk; return 1; }
  [ -L /opt ] && $BB rm /opt
  $BB mkdir -p /opt
  # there is no journal: check after every unclean shutdown
  $T/e2fsck -p $m/b315/$N > $R/fsck 2>&1
  # power was lost during a write: -p gives up, -y repairs, leftovers go to lost+found
  [ $? -lt 4 ] || $T/e2fsck -y $m/b315/$N >> $R/fsck 2>&1
  [ $? -lt 4 ] || { bad "Файл Entware на флешке повреждён. Удалите b315/entware.img и поставьте Entware заново"; return 1; }
  # one thread: with several libfuse forgets to remove deleted open files
  $T/fuse2fs -s -o noatime,dev,suid,cache_size=4m $m/b315/$N /opt > $R/mount 2>&1
  up || { bad "Не удалось подключить Entware"; return 1; }
  echo $m > $R/disk
}
users() { # processes that keep /opt busy
  for p in /proc/[0-9]*; do
    case "$($BB readlink $p/exe) $($BB readlink $p/cwd)" in /opt/*|*" /opt"|*" /opt/"*) echo ${p##*/} ;; esac
  done
}
detach() {
  for p in $(users); do kill $p; done; $BB sleep 1
  for p in $(users); do kill -9 $p; done
  $BB umount /opt 2>/dev/null || $BB umount -l /opt
  # the drive may be unmounted only after the image is written
  i=0; while [ -n "$($BB pidof fuse2fs)" ] && [ $i -lt 15 ]; do [ $i = 8 ] && kill $($BB pidof fuse2fs); $BB sleep 1; i=$((i+1)); done
  $BB rm -f $R/disk; sync
}
start() {
  state starting; : > $R/error; : > $R/services
  attach || return 1
  int || [ -f /opt/etc/.b315-ok ] || { detach; bad "В файле Entware нет системы, поставьте её заново"; return 1; }
  $BB rm -f /opt/tmp/.fuse_hidden*
  # services listen on all interfaces: close them from the internet first
  : > $R/up; wall
  services start; state on
}
stop() { up || return; services stop; detach; $BB rm -f $R/up; wall; }
lost() { # the drive was pulled out: the image is gone, waiting for it would hang
  for p in $($BB pidof fuse2fs); do kill -9 $p; done
  for p in $(users); do kill -9 $p; done
  $BB umount -l /opt 2>/dev/null; $BB rm -f $R/disk $R/up; wall
}
tick() {
  [ -d "/proc/$(cat $R/hold 2>/dev/null || echo -)" ] && return # the installer is working with the files
  if ! on; then stop; state off; return; fi
  if up; then
    [ ! -f $R/disk ] || [ -n "$($BB pidof fuse2fs)" ] || { lost; state starting; return; }
    state on; return
  fi
  [ -f $R/wait ] && return
  start || echo 1 > $R/wait
}
once() { # one action at a time
  while ! $BB mkdir $R/lock 2>/dev/null; do
    o=$(cat $R/lock/pid 2>/dev/null); $BB sleep 1
    [ -n "$o" ] && [ ! -d /proc/$o ] && [ "$(cat $R/lock/pid 2>/dev/null)" = "$o" ] && $BB rm -rf $R/lock
  done
  echo $$ > $R/lock/pid
  "$@"; r=$?; $BB rm -rf $R/lock; return $r
}
halt() { echo 1 > $R/wait; stop; on && state nodisk; }
reconf() { $BB rm -f $R/wait; tick; }
net() { # opkg with network: whitelists of the operator hide the repository, the VPN core opens it
  core=$($BB pidof xray sing-box); v=""
  [ -n "$core" ] && [ "$(cat /var/vpn/state 2>/dev/null)" = vpn ] && v=1
  for w in "$v" $([ -n "$core" ] && [ -z "$v" ] && echo 1); do
    if [ -n "$w" ]; then export http_proxy=http://127.0.0.1:7896; else unset http_proxy; fi
    run $BB timeout -t 15 /opt/bin/wget -q -T 6 -t 1 -O /dev/null http://bin.entware.net/armv7sf-k3.2/installer/opkg.conf && return
  done
  echo "Сервер Entware недоступен. Если оператор включил белые списки, включите VPN и повторите."; return 1
}
pkg() { # $1 action, $2 package
  up || { echo "Entware не работает"; return 1; }
  case $1 in install|upgrade) # a full /online would stop AdGuard and the updates
    f=$($BB df -k /opt | $BB awk 'END{print $(NF-2)}')
    [ "$f" -ge 8192 ] || { echo "Осталось меньше 8 МБ места. Удалите лишнее или перенесите Entware на флешку установщиком."; return 1; } ;;
  esac
  case $1 in
    remove) # opkg reports a failure even when autoremove has done everything
      run /opt/bin/opkg remove --autoremove "$2"; ! run /opt/bin/opkg status "$2" | $BB grep -q '^Status: .* installed$' ;;
    update) net && run /opt/bin/opkg update ;;
    upgrade) net && run /opt/bin/opkg update && run /opt/bin/opkg upgrade ;;
    install)
      net || return 1
      [ -n "$($BB ls /opt/var/opkg-lists 2>/dev/null)" ] || run /opt/bin/opkg update || return 1
      # packages that are already in place are kept, so a retry continues after a broken download
      for n in 1 2 3; do
        ok=0; run /opt/bin/opkg install "$2" > $R/try 2>&1 && ok=1; cat $R/try
        [ $ok = 0 ] && $BB grep -q 'Failed to download' $R/try || break
      done
      $BB rm -f $R/try; [ $ok = 1 ] && services start ;;
  esac
}
job() {
  echo "$1 $2" > $R/job; : > $R/log
  if pkg "$@" >> $R/log 2>&1; then echo ok > $R/result; else echo fail > $R/result; fi
  sync; $BB rm -f $R/job /var/move/size
}
$BB mkdir -p $R; chmod 700 $R
case "$1" in
  apply) once reconf ;;
  halt) once halt ;; # before ejecting the drive or a restart
  lost) lost ;; # no lock: a package may be hanging on the dead drive
  mount) once attach ;; # for the installer
  umount) once detach ;;
  job) once job "$2" "$3" ;;
  watch)
    $BB rm -f $R/wait $R/job $R/hold; n=0
    while true; do
      once tick; n=$((n+1))
      [ $((n%6)) = 0 ] && $BB rm -f $R/wait
      $BB sleep 10
    done ;;
esac
