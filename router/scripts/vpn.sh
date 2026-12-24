#!/system/bin/busybox sh
# VPN for the LAN of B315s-22: xray or sing-box from a USB drive (folder b315), settings by b315ctl.
#   TCP goes through REDIRECT to port 7895, UDP through the TUN device b315vpn (table 105).
#   /var/vpn/state: off | vpn | direct | starting | nocore | error ; /var/vpn/active: rules for firewall_web.sh
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
export SSL_CERT_FILE=/online/b315/ca.crt
BB=/system/bin/busybox
CTL=/online/b315/b315ctl
R=/var/vpn
D=/data/webui/vpn
TUN=b315vpn
conf() { ON=0; [ -x $CTL ] && [ -s $D/conf.json ] && eval "$($CTL shell)"; }
state() { [ "$(cat $R/state 2>/dev/null)" = "$1" ] || echo $1 > $R/state; }
pid() { $BB pidof xray sing-box; }
# mode: vpn - through the core, block - no internet for VPN devices, none - straight
rules() {
  want="$1 $DEVS"; [ "$1" = none ] && want=""
  [ "$(cat $R/active 2>/dev/null)" = "$want" ] && return
  if [ -n "$want" ]; then echo "$want" > $R/active; else $BB rm -f $R/active; fi
  /data/firewall_web.sh apply
}
stop() {
  for p in $(pid); do kill $p; done; $BB sleep 1; for p in $(pid); do kill -9 $p; done
  $BB rm -f $R/running
}
verify() { # the drive is writable from the LAN: run only what was installed
  [ -f $R/sum.ok ] && [ "$(cat $R/sum.ok)" = "$(ls -l $1)" ] && return
  s=$($BB sha256sum $1 | $BB cut -d' ' -f1)
  $BB grep -q "^$s" $D/cores.sum && ls -l $1 > $R/sum.ok
}
start() {
  c=$($CTL core)
  [ -n "$c" ] || { state nocore; return 1; }
  verify $c || { echo "Файл ядра на флешке изменён, запуск запрещён" > $R/error; state error; return 1; }
  $CTL build $R/config.json 2> $R/error || { state error; return 1; }
  $BB mkdir -p /dev/net; [ -e /dev/net/tun ] || $BB ln -s /dev/tun /dev/net/tun
  GOMEMLIMIT=45MiB GOGC=50 $c run -c $R/config.json < /dev/null > $R/core.log 2>&1 &
  i=0
  while [ $i -lt 25 ]; do
    $BB sleep 1; i=$((i+1)); [ -n "$(pid)" ] || break
    if [ -d /sys/class/net/$TUN ] && $BB netstat -lnt | $BB grep -q ':7895 '; then
      for p in $(pid); do echo 900 > /proc/$p/oom_score_adj; done
      $BB ip link set $TUN up
      $BB ip route replace default dev $TUN table 105 2>/dev/null || $BB ip route add default dev $TUN table 105
      $BB ip rule | $BB grep -q 'lookup 105' || $BB ip rule add fwmark 0x5000 table 105 prio 5000
      $BB cksum < $R/config.json > $R/running; : > $R/error
      return 0
    fi
  done
  $BB tail -n 2 $R/core.log | $BB cut -c1-250 > $R/error
  stop; state error; return 1
}
tick() { # bring the system to what the settings ask for
  conf
  if [ "$ON" != 1 ]; then rules none; [ -n "$(pid)" ] && stop; state off; return; fi
  if [ -z "$(pid)" ]; then
    if [ "$BLOCK" = 1 ] && { [ "$ONLY_WL" != 1 ] || [ "$(cat $R/route 2>/dev/null)" = vpn ]; }; then rules block; else rules none; fi
    [ -z "$(cat $R/wait 2>/dev/null)" ] || return
    state starting
    start || { echo 1 > $R/wait; return; }
  fi
  if [ "$ONLY_WL" = 1 ] && [ "$(cat $R/route 2>/dev/null)" != vpn ]; then rules none; state direct; else rules vpn; state vpn; fi
}
once() { # one tick at a time
  while ! $BB mkdir $R/lock 2>/dev/null; do
    o=$(cat $R/lock/pid 2>/dev/null); $BB sleep 1
    # the owner was killed: take the lock over
    [ -n "$o" ] && [ ! -d /proc/$o ] && [ "$(cat $R/lock/pid 2>/dev/null)" = "$o" ] && $BB rm -rf $R/lock
  done
  echo $$ > $R/lock/pid
  "$@"; $BB rm -rf $R/lock
}
halt() { conf; stop; echo 1 > $R/wait; [ "$ON" = 1 ] && state nocore; tick; } # the drive is being ejected
route() { # only for "VPN when whitelists are on": two failures - VPN, first success - direct
  if $CTL direct; then $BB rm -f $R/fail; echo direct > $R/route
  else f=$(($(cat $R/fail 2>/dev/null || echo 0)+1)); echo $f > $R/fail; [ $f -ge 2 ] && echo vpn > $R/route; fi
}
reconf() { # settings changed: restart the core only if its config is different
  conf; $BB rm -f $R/wait
  if [ "$ON" = 1 ] && [ -n "$(pid)" ]; then
    if $CTL build $R/new.json 2> $R/error; then [ "$($BB cksum < $R/new.json)" = "$(cat $R/running)" ] || stop
    else stop; fi
    $BB rm -f $R/new.json
  fi
  case "$ONLY_WL" in 1) ;; *) $BB rm -f $R/route $R/fail ;; esac
  tick
}
probe() { # VPN is off: run the core for a while without any rules, only to check the servers
  conf; [ "$ON" = 1 ] && return
  echo 1 > $R/checking; : > $R/error
  if start; then
    i=0
    while [ $i -lt 20 ]; do
      $BB sleep 2; i=$((i+1)); conf
      [ "$ON" = 1 ] && break
      $CTL checked && break
    done
    $CTL delays > $R/delays.new && $BB mv $R/delays.new $R/delays
    stop
  fi
  $BB rm -f $R/checking; tick
}
check() { conf; if [ "$ON" = 1 ]; then once recheck; elif [ ! -f $R/checking ]; then once probe; fi; }
recheck() { # the core checks the servers at start and then only every 15 minutes
  conf; $BB rm -f $R/wait; [ -n "$(pid)" ] && stop; tick
}
update() {
  [ -f $R/updating ] && { echo 1 > $R/again; return; }
  echo 1 > $R/updating
  while true; do # changed while downloading: once more
    $BB rm -f $R/again; $CTL update; [ -f $R/again ] || break
  done
  $BB rm -f $R/updating; once reconf; conf; [ "$ON" = 1 ] || check
}
$BB mkdir -p $R; chmod 700 $R
case "$1" in
  apply) once reconf ;;
  update) update ;;
  stop) once halt ;;
  check) check ;;
  watch)
    $BB rm -f $R/updating $R/again $R/wait $R/checking; n=0
    while true; do
      once tick; n=$((n+1))
      # after a failed start wait a minute
      [ $((n%6)) = 0 ] && $BB rm -f $R/wait
      if [ "$ON" = 1 ] && [ "$ONLY_WL" = 1 ] && [ $((n%6)) = 1 ]; then route; fi
      # subscriptions: every 12 hours, first time 2 minutes after boot
      if [ "$ON" = 1 ] && [ $((n%4320)) = 12 ]; then update; fi
      # a subscription marked "only through VPN" was waiting for the VPN
      if [ "$ON" = 1 ] && [ $((n%6)) = 3 ] && [ -n "$(pid)" ] && $BB grep -q '"status": "novpn"' $D/conf.json; then update; fi
      # no server answered: most likely there was no internet during the check, repeat it
      if [ "$ON" = 1 ] && [ $((n%12)) = 6 ] && [ -n "$(pid)" ] && $CTL dead; then once recheck; fi
      $BB sleep 10
    done ;;
esac
