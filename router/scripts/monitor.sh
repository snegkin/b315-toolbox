#!/system/bin/busybox sh
# Counters of the router for the "Monitoring" page. All of it is read from /proc, nothing is written to flash.
#   sample   one line of raw counters, the page turns them into rates
#   more     JSON: processes, partitions, firewall rules that blocked something
#   watch    service: history in memory, /var/mon/h - an hour every 10 s, /var/mon/d - a day every 2 min
#   /data/webui/monitor = 0 - no history
# Fields: up user system irq iowait idle load1 memtotal memfree cache | mobile: rx tx rxpkt txpkt bad |
#         wifi: rx tx | cable: rx tx | connections blocked | usb: read write (sectors) | temperature (0.1 C, -1 - none) |
#         context switches, interrupts, forks, threads | own TCP: established, sent, resent segments | connections: new, invalid
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
DEVB=${DEVB:-/dev/block}; SYSB=${SYSB:-/sys/block}
for a in awk cat dd df grep mkdir mv rm sed sleep tail tr wc; do eval "$a() { $BB $a \"\$@\"; }"; done
M=/var/mon
drops() { iptables -vnxL; iptables -t mangle -vnxL; ip6tables -vnxL; }
sample() {
  dev=$($BB ip route 2>/dev/null | awk '$1=="default"{for(i=1;i<NF;i++) if($i=="dev"){print $(i+1); exit}}')
  t=$(cat "/sys/class/thermal/temp:pa0/val" 2>/dev/null); case "$t" in ""|0|*[!0-9]*) t=-1 ;; esac
  x=""; for f in ct=/proc/sys/net/netfilter/nf_conntrack_count cs=/proc/net/stat/nf_conntrack disk=/proc/diskstats; do # awk stops at a missing file
    [ -r ${f#*=} ] && x="$x k=${f%%=*} ${f#*=}"
  done
  drops 2>/dev/null | awk -v dev="$dev" -v t="$t" '
    function hx(s,  i,v) {v=0; for(i=1;i<=length(s);i++) v=v*16+index("0123456789abcdef",substr(s,i,1))-1; return v}
    k=="up" {up=$1}
    k=="stat" && $1=="cpu" {us=$2+$3; sy=$4; id=$5; wa=$6; ir=$7+$8+$9}
    k=="stat" && $1=="ctxt" {cs=$2}
    k=="stat" && $1=="intr" {it=$2}
    k=="stat" && $1=="processes" {fk=$2}
    k=="load" {ld=$1; split($4,a,"/"); th=a[2]}
    k=="snmp" && $1=="Tcp:" && $2 ~ /^[0-9]/ {te=$10; ts=$12; tr=$13}
    k=="mem" {if($1=="MemTotal:") mt=$2; if($1=="MemFree:") mf=$2; if($1=="Cached:"||$1=="Buffers:") mc+=$2}
    k=="net" && /:/ {
      i=index($0,":"); n=substr($0,1,i-1); gsub(/ /,"",n); split(substr($0,i+1),a," ")
      if(n==dev) {r=a[1]; w=a[9]; rp=a[2]; wp=a[10]; e=a[3]+a[4]+a[11]+a[12]}
      if(n ~ /^wl0/) {xr+=a[1]; xw+=a[9]}
      if(n=="eth0") {cr=a[1]; cw=a[9]}
    }
    k=="ct" {ct=$1}
    k=="cs" && $1 !~ /^e/ {cn+=hx($3); ci+=hx($4)}
    k=="disk" && $3 ~ /^sd[a-z]$/ {dr+=$6; dw+=$10}
    k=="fw" && ($3=="DROP"||$3=="REJECT") {fw+=$1}
    END {printf "%s %.0f %.0f %.0f %.0f %.0f %s %d %d %d %.0f %.0f %.0f %.0f %.0f %.0f %.0f %.0f %.0f %d %.0f %.0f %.0f %d %.0f %.0f %.0f %d %d %.0f %.0f %.0f %.0f\n", up,us,sy,ir,wa,id,ld,mt,mf,mc,r,w,rp,wp,e,xr,xw,cr,cw,ct,fw,dr,dw,t,cs,it,fk,th,te,ts,tr,cn,ci}
  ' k=up /proc/uptime k=stat /proc/stat k=load /proc/loadavg k=mem /proc/meminfo k=net /proc/net/dev $x k=snmp /proc/net/snmp k=fw -
}
bytes() { dd if=$1 bs=512 skip=$2 count=1 2>/dev/null | $BB hexdump -v -e '1/1 "%u "'; }
# used KB of a drive that is not mounted, from its own service records, read only.
# FAT32: free clusters in FSInfo, exFAT: percent in use. Nothing is printed for the rest or after an unclean removal
unmounted() {
  s=$(bytes $1 0); set -- $1 $(echo "$s" | awk '
    function n(o,c,  v) {v=0; while(c-->0) v=v*256+$(o+c+1); return v}
    $4==69 && $5==88 && $6==70 && $113<=100 && int($107/2)%2==0 {b=1; for(i=0;i<$109;i++) b*=2; printf "x %.0f", n(72,8)*b/1024*$113/100}  # awk here has no powers
    $83==70 && $84==65 && $85==84 && $86==51 && $66%2==0 && $14>0 {
      printf "f %d %.0f %.0f", n(48,2)*n(11,2)/512, int((n(32,4)-n(14,2)-$17*n(36,4))/$14), $14*n(11,2)/1024}')
  case "$2" in
    x) echo $3 ;;
    f) bytes $1 $3 | awk -v c=$4 -v k=$5 '
      function n(o,c,  v) {v=0; while(c-->0) v=v*256+$(o+c+1); return v}
      n(484,4)==1631679090 {f=n(488,4); if(f<=c) printf "%.0f", (c-f)*k}' ;;
  esac
}
more() {
  read -r up z < /proc/uptime
  # kernel threads have no memory, they are shown if they ever worked
  p=$(cat /proc/[0-9]*/stat 2>/dev/null | awk '{
    a=index($0,"("); s=$0; b=0; while((i=index(s,")"))>0){b+=i; s=substr(s,i+1)}
    if(a<1||b<a) next
    n=substr($0,a+1,b-a-1); gsub(/[^A-Za-z0-9 ._:\/+-]/,"",n); split(substr($0,b+2),f," ")
    c=f[12]+f[13]; m=f[22]*4; if(m>0||c>20) printf "%s[%d,\"%s\",%d,%d]",(q++?",":""),$1,n,c,m}')
  u=$(awk '($1 ~ /^\/dev\/(block\/)?sd/ || $1=="/dev/fuse" || $3 ~ /^fuse/) && $2 !~ /\\/ && !($1 ~ /sd/ && s[$1]++) {print $2}' /proc/mounts)
  d=""; for m in /online /data /system /app /app/webroot $u; do
    l=$(df -k $m 2>/dev/null | tail -n 1 | awk -v m="$m" 'NF>=5 && $NF==m {gsub(/["\\]/,"",m); printf "[\"%s\",%d,%d]",m,$(NF-4),$(NF-3)}')
    [ -n "$l" ] && d="${d:+$d,}$l"
  done
  for x in $SYSB/sd[a-z]; do # drives that are plugged in but not mounted
    [ -d $x ] || continue; l=""
    for y in $x/${x##*/}[0-9]*; do [ -d $y ] && l="$l $y"; done
    for y in ${l:-$x}; do
      n=${y##*/}; grep -q "/$n " /proc/mounts && continue
      s=$(unmounted $DEVB/$n); d="${d:+$d,}[\"$n\",$(($(cat $y/size) / 2)),${s:--1},1]"
    done
  done
  # chains: v is 4 or 6
  r=$({ echo "v 4"; iptables -vnxL; iptables -t mangle -vnxL; echo "v 6"; ip6tables -vnxL; } 2>/dev/null | awk '
    $1=="v" {v=$2; next}
    $1=="Chain" {c=$2; next}
    ($3=="DROP"||$3=="REJECT") && $1>0 {
      if(v==4) {i=6; o=7; s=8} else {i=5; o=6; s=7; if($5=="--") {i=6; o=7; s=8}}
      x=""; for(j=s+2;j<=NF;j++) x=x (x==""?"":" ") $j
      gsub(/[^A-Za-z0-9 .:,\/_!=-]/,"",x)
      printf "%s[%d,\"%s\",\"%s\",\"%s\",\"%s\",\"%s\",\"%s\",%.0f]",(q++?",":""),v,c,$4,$i,$s,$(s+1),x,$1}')
  i=$(awk '/:/ {a=index($0,":"); n=substr($0,1,a-1); gsub(/[^A-Za-z0-9._-]/,"",n); split(substr($0,a+1),f," ")
    if(f[2]+f[10]>0) printf "%s[\"%s\",%.0f,%.0f,%.0f,%.0f,%.0f,%.0f]",(q++?",":""),n,f[1],f[9],f[2],f[10],f[3]+f[11],f[4]+f[12]}' /proc/net/dev)
  max=$(cat /proc/sys/net/netfilter/nf_conntrack_max 2>/dev/null)
  echo "{\"up\":$up,\"ctmax\":${max:-0},\"procs\":[$p],\"disks\":[$d],\"rules\":[$r],\"ifs\":[$i]}"
}
trim() { # file, lines to keep: the file is cut when a quarter longer
  [ "$(wc -l < $M/$1)" -gt $(($2 * 5 / 4)) ] && tail -n $2 $M/$1 > $M/t && mv $M/t $M/$1
}
case "$1" in
  sample) sample ;;
  more) more ;;
  watch)
    n=0
    while true; do
      if [ "$(cat /data/webui/monitor 2>/dev/null)" = 0 ]; then rm -rf $M; n=0
      else
        mkdir -p $M; l=$(sample)
        echo "$l" >> $M/h
        [ $((n % 12)) = 0 ] && { echo "$l" >> $M/d; trim h 360; trim d 720; }
        n=$((n+1))
      fi
      sleep 10
    done ;;
esac
