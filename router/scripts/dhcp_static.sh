#!/system/bin/busybox sh
# Static DHCP for B315s-22: pairs from staticaddr.xml are preloaded into the dhcps lease table.
# usage: dhcp_static.sh once | (no args) = watch loop
export PATH=/system/bin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
D=/var/dhcp/dhcps
X=/data/userdata/lan/staticaddr.xml
P=/var/dhcp_pairs
N=/var/dhcp_newleases
ipb() { IFS=. read -r a b c d <<EOT
$1
EOT
$BB printf "\\$($BB printf %03o $a)\\$($BB printf %03o $b)\\$($BB printf %03o $c)\\$($BB printf %03o $d)"; }
macb() { IFS=: read -r a b c d e f <<EOT
$1
EOT
for h in $a $b $c $d $e $f; do $BB printf "\\$($BB printf %03o 0x$h)"; done; }
# dhcps loads 128-byte records: mac[16] ip[4] expires_be[4] pad; it saves 124-byte ones, so convert
rec() { macb $1; $BB printf '\000\000\000\000\000\000\000\000\000\000'; cat $2; $BB printf "$3"; $BB dd if=/dev/zero bs=104 count=1 2>/dev/null; }
pairs() {
  en=0; hw=""
  while read -r l; do
    v="${l#*>}"; v="${v%%<*}"
    case "$l" in
      "<HostEnabled>"*) en="$v" ;;
      "<HostHw>"*) hw="$v" ;;
      "<HostIp>"*) [ "$en" = "1" ] && [ ${#hw} -eq 17 ] && [ -n "$v" ] && echo "$($BB echo $hw | $BB tr a-f A-F) $v" ;;
    esac
  done < $X
}
apply() {
  pairs > $P
  [ -s $P ] || return 0
  : > $N
  while read -r m i; do
    ipb $i > /var/dhcp_ip
    rec $m /var/dhcp_ip '\017\377\377\377' >> $N
  done < $P
  # keep leases of all other clients
  k=0; t=$(($($BB wc -c < $D/leases) / 124))
  while [ $k -lt $t ]; do
    $BB dd if=$D/leases of=/var/dhcp_rec bs=124 skip=$k count=1 2>/dev/null
    m=$($BB dd if=/var/dhcp_rec bs=17 count=1 2>/dev/null)
    $BB dd if=/var/dhcp_rec of=/var/dhcp_ip bs=1 skip=20 count=4 2>/dev/null
    q=$(cat /var/dhcp_ip)
    keep=1
    while read -r m2 i2; do
      [ "$m" = "$m2" ] && keep=0
      [ "$q" = "$(ipb $i2)" ] && keep=0
    done < $P
    [ $keep = 1 ] && [ ${#m} -eq 17 ] && rec $m /var/dhcp_ip '\000\001\121\200' >> $N
    k=$((k+1))
  done
  read -r p < $D/pid
  $BB grep -q dhcps /proc/$p/cmdline || return 1
  # the router's own watchdog restarts dhcps
  kill -9 $p
  cat $N > $D/leases
  w=0
  while [ $w -lt 30 ]; do
    sleep 1; w=$((w+1)); read -r o < $D/pid
    [ -n "$o" ] && [ "$o" != "$p" ] && [ -d /proc/$o ] && break
  done
}
state() { read -r s < $D/pid; echo "$s $($BB md5sum < $X)"; }
if [ "$1" = "once" ]; then apply; exit; fi
last=""
while true; do
  if [ -s $D/pid ] && [ "$(state)" != "$last" ]; then apply; last="$(state)"; fi
  sleep 10
done
