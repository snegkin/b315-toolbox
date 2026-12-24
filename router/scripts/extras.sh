#!/system/bin/busybox sh
# Extras for B315s-22: AdGuard Home (/online/agh) and daily restart.
#   /data/webui/agh = 1        ad filter on
#   /data/webui/agh_allow      domains never blocked, one per line
#   /data/webui/reboot = HH:MM daily restart time
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
export LD_LIBRARY_PATH=/app/lib:/system/lib
BB=/system/bin/busybox
D=/data/webui
A=/online/agh
on() { [ "$(cat $D/agh 2>/dev/null)" = 1 ]; }
conf() {
  $BB cat <<C
http:
  address: 127.0.0.1:3000
users: []
dns:
  bind_hosts:
    - 0.0.0.0
  port: 5353
  ratelimit: 0
  upstream_dns:
    - 77.88.8.8
    - 1.1.1.1
    - '[/cpe/home/lan/]127.0.0.1:53'
  bootstrap_dns:
    - 77.88.8.8
  upstream_mode: load_balance
  cache_size: 1048576
  use_private_ptr_resolvers: false
querylog:
  enabled: false
  file_enabled: false
statistics:
  enabled: false
filters:
  - enabled: true
    url: https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt
    name: AdGuard DNS filter
    id: 1
filtering:
  filtering_enabled: true
  protection_enabled: true
  filters_update_interval: 72
C
  if [ -s $D/agh_allow ]; then
    echo "user_rules:"
    while read -r d; do echo "  - '@@||$d^\$important'"; done < $D/agh_allow
  else echo "user_rules: []"; fi
  echo "schema_version: 29"
}
pid() { $BB pidof AdGuardHome; }
stop() { for p in $(pid); do kill $p; done; $BB sleep 2; for p in $(pid); do kill -9 $p; done; }
start() {
  conf > $A/conf.yaml
  cd $A
  GOMEMLIMIT=40MiB GOGC=50 SSL_CERT_FILE=$A/ca.crt ./AdGuardHome -c $A/conf.yaml -w $A --no-check-update < /dev/null > /var/agh.log 2>&1 &
  $BB sleep 1
  # if memory runs out, the filter goes first, not the router
  for p in $(pid); do echo 1000 > /proc/$p/oom_score_adj; done
}
ready() { [ -s $A/data/filters/1.txt ] && [ -n "$(pid)" ] && $BB netstat -lnu | $BB grep -q ':5353 '; }
sync_dns() { # send DNS of the LAN to the filter only while it works
  if on && ready; then
    [ -f /var/agh_ok ] || { : > /var/agh_ok; /data/firewall_web.sh apply; }
  elif [ -f /var/agh_ok ]; then
    $BB rm -f /var/agh_ok; /data/firewall_web.sh apply
  fi
}
min() { h=${1%:*}; m=${1#*:}; echo $((${h#0} * 60 + ${m#0})); }
hour() { [ $((($(min $2) - $(min ${1:-03:00}) + 1440) % 1440)) -lt 60 ]; } # is $2 within an hour after $1
case "$1" in
  agh) # settings changed
    $BB rm -f /var/agh_ok; /data/firewall_web.sh apply
    stop; on && start; exit 0 ;;
  watch)
    fails=0; wait=0
    while true; do
      if on; then
        if [ -z "$(pid)" ]; then
          sync_dns
          if [ $wait -gt 0 ]; then wait=$((wait-1))
          else start; fails=$((fails+1)); [ $fails -ge 3 ] && { wait=60; fails=0; }; fi
        fi
      elif [ -n "$(pid)" ]; then stop; fi
      sync_dns
      t=$(cat $D/reboot 2>/dev/null)
      if [ -n "$t" ] && [ ! -f /var/update/job ] && [ "$($BB date +%H:%M)" = "$t" ] && [ "$($BB date +%Y)" -ge 2026 ]; then
        read -r u z < /proc/uptime
        if [ "${u%%.*}" -gt 600 ]; then [ -x /data/entware.sh ] && /data/entware.sh halt; sync; atc 'AT^RESET'; $BB sleep 25; reboot; fi
      fi
      # updates by the schedule: once within an hour after the chosen time
      if hour "$(cat $D/update.time 2>/dev/null)" "$($BB date +%H:%M)"; then
        [ -n "$upd" ] || { upd=1; ( /data/update.sh auto < /dev/null > /dev/null 2>&1 & ); }
      else upd=; fi
      $BB sleep 10
    done ;;
esac
