#!/system/bin/busybox sh
# Own firewall rules for B315s-22. Rules file /data/webui/fw:
#   id B mac|- dst|- any|tcp|udp port|- name...      block outgoing
#   id I allow|deny src|- icmp|tcp|udp|both port|- name...   from the internet to the router
#   id F tcp|udp|both ext_port lan_ip int_port name... port forward
export PATH=/system/bin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
R=/data/webui/fw
# /data/webui/sip = 0: SIP proxy stopped, its ports closed from the internet
sipoff() { [ "$(cat /data/webui/sip 2>/dev/null)" = 0 ]; }
sip() {
  c=/var/alg/siproxd.conf
  if sipoff; then
    for p in $($BB pidof siproxd); do kill -9 $p; done
  elif [ -s $c ] && [ -z "$($BB pidof siproxd)" ]; then
    LD_LIBRARY_PATH=/app/lib:/system/lib siproxd --config $c < /dev/null > /dev/null 2>&1
  fi
}
chain() { # iptables-cmd table chain parent
  $1 -t $2 -N $3 2>/dev/null
  $1 -t $2 -F $3
}
jump() { # keep our jump first
  $1 -t $2 -D $4 -j $3 2>/dev/null
  $1 -t $2 -I $4 1 -j $3
}
# /data/webui/ttl = N: TTL of everything sent to the internet; 0 or no file = untouched
ttl() { v=$(cat /data/webui/ttl 2>/dev/null); [ -n "$v" ] && [ "$v" != 0 ]; }
apply() {
  # one run at a time
  i=0; while ! $BB mkdir /var/fw.lock 2>/dev/null; do i=$((i+1)); [ $i -gt 15 ] && break; $BB sleep 1; done
  rules
  $BB rmdir /var/fw.lock 2>/dev/null
}
incoming() { # $1 = allow: before our own DROP rules; $1 = deny: the first hook, so port forwards are covered too
  [ -s $R ] || return
  while read -r id k a b c d n; do
    [ "$k" = I ] && [ "$a" = "$1" ] || continue
    s=""; [ "$b" != - ] && s="-s $b"
    pt=""; [ "$d" != - ] && pt="--dport $d"
    if [ "$c" = both ]; then pl="tcp udp"; else pl="$c"; fi
    for p in $pl; do
      if [ "$a" = deny ]; then
        [ $p = icmp ] && pt="--icmp-type 8"
        iptables -t mangle -A WEB_MARK -i wan0 $s -p $p $pt -m state --state NEW -j DROP
      elif [ $p = icmp ]; then
        iptables -A WEB_INPUT -i wan0 $s -p icmp --icmp-type 8 -m limit --limit 10/sec --limit-burst 20 -j ACCEPT
        [ -n "$s" ] || ip6tables -A WEB_INPUT -i wan0 -p icmpv6 --icmpv6-type 128 -m limit --limit 10/sec --limit-burst 20 -j ACCEPT
      else
        iptables -A WEB_INPUT -i wan0 $s -p $p $pt -j ACCEPT
        [ -n "$s" ] || ip6tables -A WEB_INPUT -i wan0 -p $p $pt -j ACCEPT
      fi
    done
  done < $R
}
# VPN: /var/vpn/active = "vpn|block MAC MAC..." (no MACs - all devices), written by vpn.sh
vpn() {
  chain iptables mangle WEB_MARK; chain iptables nat WEB_VPN; chain iptables mangle WEB_VPNM
  [ -s /var/vpn/active ] || return
  read -r mode macs < /var/vpn/active
  # the core's own port: nobody may connect to it directly (it would loop)
  iptables -t mangle -A WEB_MARK -i br0 -d 192.168.0.0/16 -p tcp --dport 7895 -j DROP
  iptables -t mangle -A WEB_MARK -i wan0 -p tcp --dport 7895 -j DROP
  # answers of port forwards go back the way they came
  iptables -t mangle -A WEB_VPNM -m conntrack --ctdir REPLY -j RETURN
  for n in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/3; do
    iptables -t nat -A WEB_VPN -d $n -j RETURN; iptables -t mangle -A WEB_VPNM -d $n -j RETURN
  done
  if [ "$mode" = block ]; then iptables -t mangle -A WEB_VPNM -j DROP
  else
    # redirected traffic skips FORWARD: repeat the blocking rules here
    if [ -s $R ]; then
      while read -r id k a b c d n; do
        [ "$k" = B ] || continue
        m=""; [ "$a" != - ] && m="-m mac --mac-source $a"; d4=""; [ "$b" != - ] && d4="-d $b"; pt=""; pl="$c"
        if [ "$d" = - ]; then [ "$c" = any ] && pl=all; else pt="--dport $d"; [ "$c" = any ] && pl="tcp udp"; fi
        for p in $pl; do iptables -t mangle -A WEB_VPNM $m $d4 -p $p $pt -j DROP; done
      done < $R
    fi
    iptables -t mangle -A WEB_VPNM -p udp -j MARK --set-mark 0x5000
    iptables -t nat -A WEB_VPN -p tcp -j REDIRECT --to-ports 7895
    iptables -A WEB_FORWARD -i b315vpn -j ACCEPT
  fi
  if [ -n "$macs" ]; then
    for x in $macs; do
      iptables -t mangle -A WEB_MARK -i br0 -m mac --mac-source $x -j WEB_VPNM
      iptables -t nat -A WEB_PRE -i br0 -m mac --mac-source $x -p tcp -j WEB_VPN
    done
  else iptables -t mangle -A WEB_MARK -i br0 -j WEB_VPNM; iptables -t nat -A WEB_PRE -i br0 -p tcp -j WEB_VPN; fi
}
rules() {
  chain iptables filter WEB_FORWARD; chain ip6tables filter WEB_FORWARD; chain iptables nat WEB_PRE; chain iptables filter WEB_INPUT; chain ip6tables filter WEB_INPUT
  chain iptables mangle WEB_TTL; chain ip6tables mangle WEB_TTL
  if ttl; then
    iptables -t mangle -A WEB_TTL -o wan0 -j TTL --ttl-set $v
    ip6tables -t mangle -A WEB_TTL -o wan0 -j HL --ttl-set $v
  fi
  if [ -f /var/agh_ok ]; then
    for p in udp tcp; do iptables -t nat -A WEB_PRE -i br0 -p $p --dport 53 -j REDIRECT --to-ports 5353; done
  fi
  incoming allow
  if sipoff; then
    for p in 5060 7070:7079 56005:56020; do
      iptables -A WEB_INPUT -i wan0 -p udp --dport $p -m state --state NEW -j DROP
    done
  fi
  # services of Entware listen on all interfaces
  if [ -f /var/entware/up ]; then
    iptables -A WEB_INPUT -i wan0 -p tcp -m state --state NEW -j DROP
    ip6tables -A WEB_INPUT -i wan0 -p tcp -m state --state NEW -j DROP
  fi
  if [ -s $R ]; then
    while read -r id k a b c d n; do
      if [ "$k" = B ]; then
        m="-i br0"; [ "$a" != - ] && m="$m -m mac --mac-source $a"
        d4=""; [ "$b" != - ] && d4="-d $b"
        if [ "$d" = - ]; then
          if [ "$c" = any ]; then pl="all"; else pl="$c"; fi; pt=""
        else
          if [ "$c" = any ]; then pl="tcp udp"; else pl="$c"; fi; pt="--dport $d"
        fi
        for p in $pl; do
          iptables -A WEB_FORWARD $m ! -o br0 $d4 -p $p $pt -j REJECT
          [ "$b" = - ] && ip6tables -A WEB_FORWARD $m ! -o br0 -p $p $pt -j DROP
        done
      elif [ "$k" = F ]; then
        if [ "$a" = both ]; then pl="tcp udp"; else pl="$a"; fi
        case "$b" in *:*) to="$c"; ip="$b" ;; *) to="$c:$d"; ip="$d" ;; esac
        for p in $pl; do
          iptables -t nat -A WEB_PRE -i wan0 -p $p --dport $b -j DNAT --to-destination $to
          iptables -A WEB_FORWARD -i wan0 -d $c -p $p --dport $ip -j ACCEPT
        done
      fi
    done < $R
  fi
  # without the proxy SIP phones at home must go straight out
  sipoff && iptables -t nat -A WEB_PRE -i br0 -p udp --dport 5060 -j ACCEPT
  vpn
  incoming deny
  jump iptables mangle WEB_MARK PREROUTING
  jump iptables filter WEB_FORWARD FORWARD; jump ip6tables filter WEB_FORWARD FORWARD; jump iptables nat WEB_PRE PREROUTING; jump iptables filter WEB_INPUT INPUT; jump ip6tables filter WEB_INPUT INPUT
  jump iptables mangle WEB_TTL POSTROUTING; jump ip6tables mangle WEB_TTL POSTROUTING
}
first() { [ "$($1 -t $2 -S $4 | $BB sed -n '2p')" = "-A $4 -j $3" ]; }
ok() { first iptables filter WEB_FORWARD FORWARD && first ip6tables filter WEB_FORWARD FORWARD && first iptables nat WEB_PRE PREROUTING && first iptables filter WEB_INPUT INPUT && first ip6tables filter WEB_INPUT INPUT && first iptables mangle WEB_MARK PREROUTING && first iptables mangle WEB_TTL POSTROUTING && first ip6tables mangle WEB_TTL POSTROUTING; }
case "$1" in
  apply) apply; ok ;;
  sip) sip; apply; ok ;;
  watch) # the router rebuilds its own rules on reconnect: put ours back
    while true; do { [ -s $R ] || sipoff || ttl || [ -f /var/agh_ok ] || [ -f /var/vpn/active ]; } && ! ok && apply; sipoff && sip; $BB sleep 10; done ;;
esac
