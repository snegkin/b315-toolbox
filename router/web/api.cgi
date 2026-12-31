#!/system/bin/busybox sh
# API страницы управления B315s-22 (порт 5080)
umask 077
BB=/system/bin/busybox
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
for a in awk sed grep tr head cut cat cmp rm mv mkdir sleep sync hexdump cryptpw printf rmdir; do eval "$a() { $BB $a \"\$@\"; }"; done
CONF=/var/dhcp/dhcps/config
LEASES=/var/dhcp/dhcps/leases
X=/data/userdata/lan/staticaddr.xml
DATA=/data/webui
PW=$DATA/passwd
NAMES=$DATA/names
RUN=/var/webui
[ -d $DATA ] || mkdir -p $DATA
[ -d $RUN ] || mkdir -p $RUN

COOKIE=""
out() {
  echo "Content-Type: application/json; charset=utf-8"
  echo "Cache-Control: no-store"
  echo "X-Content-Type-Options: nosniff"
  [ -n "$COOKIE" ] && echo "Set-Cookie: $COOKIE"
  echo ""
  echo "$1"
  exit 0
}
err() { out "{\"err\":\"$1\"}"; }
now() { read -r u z < /proc/uptime; echo "${u%%.*}"; }
rnd() { hexdump -n 16 -v -e '1/1 "%02x"' /dev/urandom; }
conf() { awk -v k="$1" -v o="$2" '$1==k && (o=="" || $2==o) {print (o==""?$2:$3); exit}' $CONF; }

ROUTER=$(conf Option router)
# DHCP выключен: адрес берём у самой сети
[ -n "$ROUTER" ] || ROUTER=$($BB ip addr show br0 2>/dev/null | sed -n 's/^ *inet \([0-9.]*\).*/\1/p' | head -n 1)
NET="${ROUTER%.*}"
[ -n "$NET" ] || err "Не удалось прочитать настройки сети"
# только из домашней сети
case "$REMOTE_ADDR" in "$NET".*|*[:\[]"$NET".*) ;; *) err "Доступ только из домашней сети" ;; esac
# защита от подмены DNS
case "$HTTP_HOST" in ""|"$ROUTER"|"$ROUTER":*|homerouter.cpe|homerouter.cpe:*) ;; *) err "Откройте страницу по адресу http://$ROUTER:5080" ;; esac

BODY=""
if [ "$REQUEST_METHOD" = "POST" ]; then
  case "$CONTENT_LENGTH" in ""|*[!0-9]*) err "Пустой запрос" ;; esac
  [ "$CONTENT_LENGTH" -le 16384 ] || err "Слишком большой запрос"
  BODY=$(head -c "$CONTENT_LENGTH")
fi
arg() {
  v=$(printf '%s' "$BODY" | tr '&' '\n' | sed -n "s/^$1=//p" | head -n 1 | tr '+' ' ')
  [ -n "$v" ] && $BB httpd -d "$v"
}
post() { [ "$REQUEST_METHOD" = "POST" ] || err "Нужен POST-запрос"; }

SID=$(printf '%s' "$HTTP_COOKIE" | tr ';' '\n' | sed -n 's/^ *b315sid=\([0-9a-f]\{32\}\)$/\1/p' | head -n 1)
CSRF=""
AUTH=0
if [ -n "$SID" ] && [ -f "$RUN/s_$SID" ]; then
  read -r t CSRF < "$RUN/s_$SID"
  if [ $(($(now) - t)) -lt 43200 ]; then AUTH=1; else rm -f "$RUN/s_$SID"; fi
fi
session() {
  # чистим просроченные входы
  for f in $RUN/s_*; do
    [ -f "$f" ] || continue
    read -r t z < "$f"; [ $(($(now) - t)) -lt 43200 ] || rm -f "$f"
  done
  SID=$(rnd); CSRF=$(rnd)
  echo "$(now) $CSRF" > "$RUN/s_$SID"
  COOKIE="b315sid=$SID; Path=/; HttpOnly; SameSite=Strict; Max-Age=43200"
}
need() { [ $AUTH = 1 ] || out '{"err":"Войдите заново","auth":0}'; }
csrf() { post; need; [ -n "$CSRF" ] && [ "$(arg csrf)" = "$CSRF" ] || err "Обновите страницу и повторите"; }

hash() { printf '%s\n' "$1" | cryptpw -m sha512 -P 0 -S "$2" 2>/dev/null; }
setpw() {
  salt=$(rnd | cut -c1-16); h=$(hash "$1" "$salt")
  case "$h" in '$6$'*) ;; *) err "Не удалось сохранить пароль" ;; esac
  echo "$salt $h" > $PW.new && mv $PW.new $PW && sync
}
checkpw() { [ -s $PW ] || return 1; read -r salt h < $PW; [ -n "$h" ] && [ "$(hash "$1" "$salt")" = "$h" ]; }
guard() {
  n=0; t=0
  [ -f $RUN/fails ] && read -r n t < $RUN/fails
  if [ "$n" -ge 5 ]; then
    [ $(($(now) - t)) -lt 60 ] && err "Слишком много попыток. Подождите минуту"
    n=0
  fi
}
fail() { echo "$((n+1)) $(now)" > $RUN/fails; sleep 1; err "${1:-Неверный пароль}"; }
# The password is the one of the stock page. $PW keeps a hash of the last one that worked:
# for telnet and for the time when the stock program does not answer.
signin() {
  p=$(arg pass); r=$(printf '%s' "$BODY" | $CTL sms auth 2>/dev/null)
  case "$r" in
    '{"ok"'*)
      if ! checkpw "$p"; then
        setpw "$p"
        [ -s $DATA/access ] && /data/router_access.sh < /dev/null > /dev/null 2>&1
      fi ;;
    '{"bad"'*) fail ;;
    *)
      [ -s $PW ] || err "Заводская программа роутера сейчас не отвечает. Повторите через минуту"
      checkpw "$p" || fail "Пароль не подошёл. Заводская программа сейчас не отвечает, поэтому подойдёт только тот пароль, с которым вы входили в прошлый раз" ;;
  esac
  rm -f $RUN/fails
}

statics() {
  awk -F'[<>]' '/<HostEnabled>/{e=$3} /<HostHw>/{m=toupper($3)} /<HostIp>/{ if (e=="1" && m!="" && $3!="") print m, $3 }' $X
}
save_statics() { # $1 = файл со строками "MAC IP"
  awk 'BEGIN{print "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<config>\n<Hosts>"}
    {n++; row(n,"1",$1,$2)}
    function row(i,e,m,p){print "<Host>\n<HostIndex>" i "</HostIndex>\n<HostEnabled>" e "</HostEnabled>\n<HostHw>" m "</HostHw>\n<HostIp>" p "</HostIp>\n</Host>"}
    END{for(i=n+1;i<=10;i++) row(i,"","",""); print "</Hosts>\n</config>"}' "$1" > $X.new
  [ "$(grep -c '<Host>' $X.new)" = 10 ] || { rm -f $X.new; return 1; }
  mv $X.new $X && sync
}
lock() {
  i=0
  while ! mkdir $RUN/lock 2>/dev/null; do
    i=$((i+1)); [ $i -gt 5 ] && { rmdir $RUN/lock 2>/dev/null; break; }; sleep 1
  done
  trap 'rmdir $RUN/lock 2>/dev/null' EXIT
}
getmac() {
  MAC=$(arg mac | tr 'a-f-' 'A-F:')
  printf '%s\n' "$MAC" | grep -qE '^([0-9A-F]{2}:){5}[0-9A-F]{2}$' && [ ${#MAC} -eq 17 ] || err "Неверный MAC-адрес"
}

# заводской API: вход не нужен, но нужна сессия; храним одну, чтобы не плодить новые
hreq() { $BB printf "GET $1 HTTP/1.0\r\nHost: $ROUTER\r\n${2:+Cookie: $2\r\n}\r\n" | $BB timeout -t 5 $BB nc 127.0.0.1 80 2>/dev/null; }
hl() {
  hs=""; [ -f $RUN/hl ] && read -r hs < $RUN/hl
  r=""; [ -n "$hs" ] && r=$(hreq "$1" "$hs")
  case "$r" in *"<response>"*) ;; *)
    hs=$(hreq /html/index.html | sed -n 's/^Set-Cookie: *\(SessionID=[A-Za-z0-9+/=]*\).*/\1/p' | head -n 1)
    echo "$hs" > $RUN/hl; r=$(hreq "$1" "$hs") ;;
  esac
  echo "$r"
}
tag() { printf '%s\n' "$1" | sed -n "s/.*<$2>\([^<]*\)<.*/\1/p" | head -n 1 | sed 's/[[:cntrl:]"\\]//g'; }
at() { $BB timeout -t 8 atc "$1" 2>/dev/null | tr -d '\r'; }

# закрепление на соте: ячейка модема 53810 = 03 00 00 00 band 01 band 01 pci(LE) freq(LE) 0 0 0 0
ZERO="00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00"
nvget() { at 'AT^NVRD=53810' | sed -n 's/^^NVRD: *16,//p' | head -n 1 | tr 'a-f' 'A-F' | sed 's/ *$//'; }
nvset() { at "AT^NVWR=53810,16,$1" > /dev/null; [ "$(nvget)" = "$1" ]; }
# привязка к оператору: CARDLOCK 1 - привязан, 2 - нет, 3 - привязан и попытки ввода кода кончились; ячейка 8268, 12 байт
FREE="01 00 00 00 02 00 00 00 0A 00 00 00"
simlock() { at 'AT^CARDLOCK?' | sed -n 's/^^CARDLOCK: *\([0-9]\),.*/\1/p' | head -n 1; }
slget() { at 'AT^NVRD=8268' | sed -n 's/^^NVRD: *12,//p' | head -n 1 | tr 'a-f' 'A-F' | sed 's/ *$//'; }
slset() { at "AT^NVWREX=8268,0,12,$(echo "$1" | sed 's/0\([0-9A-F]\)/\1/g; s/ /,/g')" > /dev/null; [ "$(slget)" = "$1" ]; }
le() { h=$($BB printf %04X $1); echo "${h#??} ${h%??}"; }
cfg() { at 'AT^SYSCFGEX?' | sed -n 's/^^SYSCFGEX: *//p' | head -n 1 | tr -cd '0-9A-Fa-f,'; }
setcfg() { at "AT^SYSCFGEX=\"$1\",3FFFFFFF,1,2,$2,," > /dev/null; [ "$(cfg)" = "$1,3FFFFFFF,1,2,$2" ]; }
# именно AT^RESET: при обычной перезагрузке модем теряет запись о закреплении
restart() { ( sleep 2; [ -x /data/entware.sh ] && /data/entware.sh halt; sync; atc 'AT^RESET'; sleep 25; reboot ) < /dev/null > /dev/null 2>&1 & }
moving() { [ -f /var/move/job ] && [ -d "/proc/$(cut -d' ' -f1 /var/move/job)" ]; }
PREV=$DATA/prevcfg
FW=$DATA/fw
CTL=/online/b315/b315ctl
isip() { printf '%s\n' "$1" | awk -F. 'NR==1&&NF==4{ok=1;for(i=1;i<=4;i++) if($i !~ /^(0|[1-9][0-9]?[0-9]?)$/ || $i>255) ok=0} END{exit !(ok&&NR==1)}'; }
isnet() { case "$1" in */*) x=${1#*/}; case "$x" in [1-9]|[12][0-9]|3[0-2]) ;; *) return 1 ;; esac ;; esac; isip "${1%%/*}"; }
isport() { printf '%s\n' "$1" | awk -F: 'NR==1&&NF<=2{ok=1;for(i=1;i<=NF;i++) if($i !~ /^[1-9][0-9]*$/ || length($i)>5 || $i>65535) ok=0; if(NF==2&&$1+0>=$2+0) ok=0} END{exit !(ok&&NR==1)}'; }

case "$QUERY_STRING" in
a=hello)
  out "{\"auth\":$AUTH,\"setup\":0,\"csrf\":\"$CSRF\"}" ;;

a=login)
  post; guard; signin; session; out "{\"ok\":1,\"csrf\":\"$CSRF\"}" ;;

a=logout)
  csrf; rm -f "$RUN/s_$SID"; COOKIE="b315sid=; Path=/; Max-Age=0"; out '{"ok":1}' ;;

a=smslogin) # the stock password was changed while this page was open
  csrf; guard; signin
  case "$r" in '{"ok"'*) out '{"ok":1}' ;; *) err "Заводская программа роутера сейчас не отвечает. Повторите через минуту" ;; esac ;;

a=simnum) # the owner's number is only a note on the SIM card, the network does not use it
  csrf; v=$(arg num | tr -d ' ()-'); t=129; case "$v" in +*) t=145 ;; esac
  printf '%s\n' "$v" | grep -qE '^\+?[0-9]{5,15}$' || err "Неверный номер"
  at 'AT+CPBS="ON"' | grep -q OK || err "SIM-карта не даёт записать номер"
  at "AT+CPBW=1,\"$v\",$t,\"\"" > /dev/null; x=$(at 'AT+CNUM'); at 'AT+CPBS="SM"' > /dev/null
  case "$x" in *"\"$v\""*) ;; *) err "SIM-карта не сохранила номер" ;; esac
  echo "$v" > $RUN/num; out '{"ok":1}' ;;

a=status)
  need
  # SIM-карту спрашиваем у модема не чаще раза в 30 секунд
  t=-99; sim=""
  [ -f $RUN/sim ] && read -r t sim < $RUN/sim
  if [ $(($(now) - t)) -ge 30 ]; then
    r=$($BB timeout -t 5 atc 'AT+CPIN?' 2>/dev/null)
    case "$r" in *READY*) sim=ready ;; *"SIM PIN"*) sim=pin ;; *"SIM PUK"*) sim=puk ;; *ERROR*) sim=none ;; *) sim=unknown ;; esac
    echo "$(now) $sim" > $RUN/sim
  fi
  # the number does not change until a restart: a new SIM card is found only then
  if [ "$sim" = ready ] && [ ! -f $RUN/num ]; then
    r=$($BB timeout -t 5 atc 'AT+CNUM' 2>/dev/null | tr -d '\r')
    case "$r" in *OK*) printf '%s\n' "$r" | sed -n 's/^+CNUM:[^,]*,"\(+\{0,1\}[0-9]\{5,15\}\)".*/\1/p' | head -n 1 > $RUN/num ;; esac
  fi
  gw=$($BB ip route 2>/dev/null | awk '$1=="default"{for(i=1;i<NF;i++) if($i=="dev"){print $(i+1); exit}}' | tr -cd 'A-Za-z0-9._-')
  tr_=$(awk -F'[: ]+' -v d="$gw" '{sub(/^ +/,"")} d!="" && $1==d {print $2, $10}' /proc/net/dev)
  rx=${tr_% *}; tx=${tr_#* }
  ip4=""; ip6=""
  if [ -n "$gw" ]; then
    ip4=$($BB ip addr show "$gw" | sed -n 's/^ *inet \([0-9.]*\).*/\1/p' | head -n 1)
    ip6=$($BB ip addr show "$gw" | sed -n 's/^ *inet6 \([23][0-9a-f:]*\).* scope global.*/\1/p' | head -n 1)
  fi
  mem=$(awk '/^MemTotal/{t=$2} /^(MemFree|Buffers|Cached):/{f+=$2} END{printf "%d,\"memtotal\":%d", t-f, t}' /proc/meminfo)
  read -r l z < /proc/loadavg
  out "{\"uptime\":$(now),\"sim\":\"$sim\",\"num\":\"$([ "$sim" = ready ] && cat $RUN/num 2>/dev/null)\",\"ip4\":\"$ip4\",\"ip6\":\"$ip6\",\"wan\":\"$gw\",\"rx\":${rx:-0},\"tx\":${tx:-0},\"memused\":$mem,\"load\":\"$l\",\"ip\":\"$ROUTER\",\"model\":\"Huawei B315s-22\"}" ;;

a=clients)
  need
  wl=$($BB cat /sys/class/net/br0/brif/wl0*/port_no 2>/dev/null | while read -r x; do echo -n "$((x)) "; done)
  statics > $RUN/st.$$
  /system/bin/brctl showmacs br0 > $RUN/br.$$ 2>/dev/null
  [ -f $NAMES ] || : > $NAMES
  hexdump -v -e '124/1 "%02x" "\n"' $LEASES > $RUN/ls.$$ 2>/dev/null
  j=$(awk -v wl=" $wl" -v self="$REMOTE_ADDR" '
    function hx(s,  i,v){v=0; s=tolower(s); for(i=1;i<=length(s);i++) v=v*16+index("0123456789abcdef",substr(s,i,1))-1; return v}
    function add(m){ if(!(m in seen)){seen[m]=1; ord[++n]=m} }
    FILENAME ~ /\/st\./ {st[$1]=$2; add($1); next}
    FILENAME ~ /\/names$/ {m=$1; sub(/^[^ ]+ /,""); nm[m]=$0; next}
    FILENAME ~ /\/br\./ { if($3=="no"){m=toupper($2); if($4<300){on[m]=1; port[m]=$1}} next}
    FILENAME ~ /\/ls\./ {
      if(length($0)<248) next
      m=""; for(i=0;i<17;i++) m=m sprintf("%c",hx(substr($0,i*2+1,2)))
      if(m !~ /^[0-9A-F:]+$/) next
      ip[m]=hx(substr($0,41,2)) "." hx(substr($0,43,2)) "." hx(substr($0,45,2)) "." hx(substr($0,47,2))
      h=""; for(i=28;i<92;i++){c=hx(substr($0,i*2+1,2)); if(c==0) break; if(c>32&&c<127&&c!=34&&c!=92) h=h sprintf("%c",c)}
      host[m]=h; add(m); next}
    FILENAME ~ /\/arp$/ { if($3=="0x2" && $6=="br0"){m=toupper($4); arp[m]=$1; add(m)} next}
    END{ printf "["; for(i=1;i<=n;i++){m=ord[i]; a=(m in arp)?arp[m]:ip[m];
      k=""; if(m in on) k=(index(wl," " port[m] " ")?"wifi":"lan");
      me=(a!="" && (self==a || index(self,":" a) || index(self,"[" a)))?1:0;
      printf "%s{\"mac\":\"%s\",\"ip\":\"%s\",\"host\":\"%s\",\"name\":\"%s\",\"online\":%d,\"kind\":\"%s\",\"fixed\":\"%s\",\"me\":%d}",(i>1?",":""),m,a,host[m],nm[m],(m in on)?1:0,k,st[m],me}
      printf "]"}' $RUN/st.$$ $NAMES $RUN/br.$$ $RUN/ls.$$ /proc/net/arp)
  rm -f $RUN/st.$$ $RUN/br.$$ $RUN/ls.$$
  s=$(conf Start); e=$(conf End); [ "$(conf EnbSrv)" != 0 ] && [ -n "$e" ] || { s=0; e=0; }
  out "{\"net\":\"$NET\",\"from\":${s##*.},\"to\":${e##*.},\"max\":10,\"list\":$j}" ;;

a=modem)
  need; lock
  g=$(hl /api/device/signal); o=$(hl /api/net/current-plmn)
  f=$(at 'AT^HFREQINFO?' | sed -n 's/^^HFREQINFO: *//p' | head -n 1 | tr -cd '0-9,')
  # carriers: "index x x x", zeros - the carrier is not in use
  ca=$(at 'AT^LCACELL?' | sed -n 's/^^LCACELL: *//p' | head -n 1 | tr -cd '0-9 ,')
  c=$(at 'AT^SYSCFGEX?' | sed -n 's/^^SYSCFGEX: *//p' | head -n 1 | tr -cd '0-9A-Fa-f,')
  # model, firmware, IMEI: do not change until a restart
  [ -s $RUN/ati ] || { i=$(at ATI); case "$i" in *IMEI:*OK*) printf '%s\n' "$i" > $RUN/ati ;; esac; }
  ati() { sed -n "s/^$1: *//p" $RUN/ati 2>/dev/null | head -n 1 | tr -cd 'A-Za-z0-9._-'; }
  j="\"model\":\"$(ati Model)\",\"fw\":\"$(ati Revision)\",\"imei\":\"$(ati IMEI)\","
  for k in pci cell_id rsrq rsrp rssi sinr rscp ecio mode; do j="$j\"$k\":\"$(tag "$g" $k)\","; done
  out "{$j\"op\":\"$(tag "$o" FullName)\",\"plmn\":\"$(tag "$o" Numeric)\",\"freq\":\"$f\",\"ca\":\"$ca\",\"cfg\":\"$c\",\"lock\":\"$(nvget)\",\"simlock\":\"$(simlock)\"}" ;;

a=bands)
  csrf; m=$(arg mode); b=$(arg bands)
  case "$m" in 00|01|02|03) ;; *) err "Неверный режим сети" ;; esac
  case "$b" in *[!0-9,]*) err "Неверный список диапазонов" ;; esac
  lo=0; hi=""; n=0
  for x in $(printf '%s' "$b" | tr ',' ' '); do
    case "$x" in 1) v=1 ;; 3) v=4 ;; 7) v=64 ;; 8) v=128 ;; 20) v=524288 ;; 38) v=0; hi=20 ;; *) err "Диапазон B$x не поддерживается" ;; esac
    lo=$((lo | v)); n=$((n+1))
  done
  [ $n -gt 0 ] || err "Выберите хотя бы один диапазон LTE"
  if [ $n -ge 6 ]; then mask=7FFFFFFFFFFFFFFF
  elif [ -n "$hi" ]; then mask=$hi$($BB printf %08X $lo)
  else mask=$($BB printf %X $lo); fi
  lock
  [ "$(nvget)" = "$ZERO" ] || err "Сначала снимите закрепление на соте"
  setcfg $m $mask || err "Модем не принял настройку"
  out '{"ok":1}' ;;

a=lock)
  csrf; b=$(arg band); pci=$(arg pci); fr=$(arg freq)
  for x in "$b" "$pci" "$fr"; do case "$x" in ""|0?*|*[!0-9]*|??????*) err "Проверьте диапазон, PCI и частоту" ;; esac; done
  [ "$pci" -le 503 ] || err "PCI должен быть от 0 до 503"
  case "$b" in
    1) v=1; lo=21100; hi=21700 ;; 3) v=4; lo=18050; hi=18800 ;; 7) v=40; lo=26200; hi=26900 ;;
    8) v=80; lo=9250; hi=9600 ;; 20) v=80000; lo=7910; hi=8210 ;; 38) v=2000000000; lo=25700; hi=26200 ;;
    *) err "Этот диапазон не поддерживается" ;;
  esac
  [ "$fr" -ge $lo ] && [ "$fr" -le $hi ] || err "Для B$b частота должна быть от $((lo/10)) до $((hi/10)) МГц"
  lock; old=$(nvget); c=$(cfg)
  [ ${#old} -eq 47 ] && [ -n "$c" ] || err "Модем не ответил, попробуйте ещё раз"
  if [ "$old" = "$ZERO" ]; then echo "$c" > $PREV; fi
  bb=$($BB printf %02X $b)
  setcfg 03 $v || err "Модем не принял диапазон"
  if ! nvset "03 00 00 00 $bb 01 $bb 01 $(le $pci) $(le $fr) 00 00 00 00"; then
    nvset "$old"; [ "$old" = "$ZERO" ] && setcfg ${c%%,*} ${c##*,}
    err "Модем не сохранил закрепление"
  fi
  restart; out '{"ok":1}' ;;

a=unlock)
  csrf; lock
  nvset "$ZERO" || err "Модем не ответил, попробуйте ещё раз"
  c=""; [ -f $PREV ] && read -r c < $PREV
  m=${c%%,*}; v=${c##*,}
  case "$m" in 00|01|02|03) ;; *) m=00; v=7FFFFFFFFFFFFFFF ;; esac
  case "$v" in ""|*[!0-9A-F]*) v=7FFFFFFFFFFFFFFF ;; esac
  setcfg $m $v || setcfg 00 7FFFFFFFFFFFFFFF
  rm -f $PREV; restart; out '{"ok":1}' ;;

a=simunlock)
  csrf; lock
  case "$(simlock)" in 1|3) ;; 2) err "Привязки к оператору нет" ;; *) err "Модем не ответил, попробуйте ещё раз" ;; esac
  old=$(slget)
  printf '%s\n' "$old" | grep -qE '^([0-9A-F]{2} ){11}[0-9A-F]{2}$' || err "Модем не дал прочитать служебную память. Ничего не изменено"
  [ "$old" != "$FREE" ] || err "На этом роутере способ не подходит: в памяти модема уже стоит «без привязки»"
  # the first copy is the factory one, never overwrite it
  [ -s $DATA/simlock.bak ] || { echo "$old" > $DATA/simlock.bak && sync; }
  [ -s $DATA/simlock.bak ] || err "Не удалось сохранить копию. Ничего не изменено"
  if ! slset "$FREE"; then
    [ "$(slget)" = "$old" ] || slset "$old" || err "Запись не удалась, и вернуть прежнее значение не получилось. Не перезагружайте роутер. Копия: /data/webui/simlock.bak"
    err "Модем не принял запись. Прежнее значение на месте"
  fi
  restart; out '{"ok":1}' ;;

a=access)
  need
  if [ "$REQUEST_METHOD" = "POST" ]; then
    csrf; tn=$(arg telnet); ad=$(arg adb)
    case "$tn" in off|pass) ;; *) err "Неверная настройка telnet" ;; esac
    case "$ad" in 0|1) ;; *) err "Неверная настройка ADB" ;; esac
    lock
    : > /data/userdata/webui.mark
    echo "$tn $ad" > $DATA/access.new && mv $DATA/access.new $DATA/access && sync
    /data/router_access.sh < /dev/null > /dev/null 2>&1
    sleep 1
  fi
  c=$($BB pgrep -l -f '^busybox telnetd ')
  case "$c" in "") s=off ;; *telnet_login*) s=pass ;; *) s=open ;; esac
  d=0; $BB pidof adbd > /dev/null && d=1
  if [ "$REQUEST_METHOD" = "POST" ]; then [ "$s" = "$tn" ] && [ "$d" = "$ad" ] || err "Не удалось применить настройку"; fi
  out "{\"telnet\":\"$s\",\"adb\":$d}" ;;

a=fw)
  need; [ -f $FW ] || : > $FW
  j=$(awk '{id=$1;k=$2;a=$3;b=$4;c=$5;d=$6;n=$0;sub(/^[^ ]+ [^ ]+ [^ ]+ [^ ]+ [^ ]+ [^ ]+ ?/,"",n);
    printf "%s{\"id\":\"%s\",\"k\":\"%s\",\"a\":\"%s\",\"b\":\"%s\",\"c\":\"%s\",\"d\":\"%s\",\"name\":\"%s\"}",(NR>1?",":""),id,k,a,b,c,d,n}' $FW)
  g=0; iptables -S FIREWALL_INPUT 2>/dev/null | grep -q -- '-i wan0 -j DROP' && iptables -S FIREWALL_FORWARD 2>/dev/null | grep -q -- '-i wan0 -j DROP' && g=1
  w=$($BB ip addr show wan0 2>/dev/null | sed -n 's/^ *inet \([0-9.]*\).*/\1/p' | head -n 1)
  g6=0; ip6tables -S SERVICE_INPUT 2>/dev/null | grep -q -- '^-A SERVICE_INPUT -i wan0 -j DROP$' && ip6tables -S FORWARD 2>/dev/null | grep -q -- '-i wan0 -m state --state NEW -j DROP' && g6=1
  sp=1; [ "$(cat $DATA/sip 2>/dev/null)" = 0 ] && sp=0
  out "{\"guard\":$g,\"guard6\":$g6,\"sip\":$sp,\"wanip\":\"$w\",\"rules\":[$j]}" ;;

a=extra)
  need
  v=$(cat $DATA/ttl 2>/dev/null); [ -n "$v" ] || v=0
  g=0; if [ "$(cat $DATA/agh 2>/dev/null)" = 1 ]; then g=1; [ -f /var/agh_ok ] && g=2; fi
  l=$([ -f $DATA/agh_allow ] && awk '{printf "%s\"%s\"",(NR>1?",":""),$1}' $DATA/agh_allow)
  h=0; [ -x /online/agh/AdGuardHome ] && h=1
  out "{\"have\":$h,\"ttl\":$v,\"agh\":$g,\"allow\":[$l],\"reboot\":\"$(cat $DATA/reboot 2>/dev/null)\",\"clock\":\"$($BB date +%H:%M)\"}" ;;

a=smslist|a=smssend|a=smsdel|a=smsread)
  csrf; [ -x $CTL ] || err "Программа b315ctl не установлена"
  out "$(printf '%s' "$BODY" | $CTL sms ${QUERY_STRING#a=sms})" ;;

a=ussd|a=ussdend|a=apn|a=apnuse|a=apndel|a=apnadd|a=ant|a=antset|a=stock|a=stockset|a=dhcp|a=dhcpset|a=wifi|a=wifiset)
  csrf; [ -x $CTL ] || err "Программа b315ctl не установлена"
  if [ "$QUERY_STRING" = a=dhcpset ] && [ "$(arg on)" = 1 ]; then # pinned addresses must stay inside
    f=$(arg from); t=$(arg to); case "$f$t" in *[!0-9]*) f=0; t=0 ;; esac
    [ -z "$f" ] || [ -z "$t" ] || [ $t -lt 1 ] || for x in $(statics | cut -d' ' -f2); do
      [ ${x##*.} -ge $f ] && [ ${x##*.} -le $t ] || err "Закреплённый адрес $x не входит в новый диапазон. Расширьте диапазон или сначала открепите адрес"
    done
  fi
  Z=$DATA/wifi_zone
  if [ "$QUERY_STRING" = a=wifi ]; then
    z=$(awk '$1 ~ /^[1-3]$/ && $2 ~ /^[a-z]+$/ {printf "%s\"%s\":\"%s\"",(n++?",":""),$1,$2}' $Z 2>/dev/null)
    out "$(printf '%s' "$BODY" | $CTL modem wifi | sed "s/^{/{\"zones\":{$z},/")"
  elif [ "$QUERY_STRING" = a=wifiset ]; then # the wall goes up before the network does
    n=$(arg id); z=$(arg zone); lock # lock uses $i
    case "$n $z" in "0 "*|[1-3]" home") z="" ;; [1-3]" guest"|[1-3]" cloud"|[1-3]" cam"|[1-3]" closed") ;; *) err "Неверная настройка" ;; esac
    cat $Z > $RUN/zone.old 2>/dev/null
    { grep -v "^$n " $RUN/zone.old; [ -z "$z" ] || echo "$n $z"; } > $Z
    back() { cat $RUN/zone.old > $Z; /data/firewall_web.sh apply > /dev/null 2>&1; }
    if ! cmp -s $Z $RUN/zone.old; then
      /data/firewall_web.sh apply > /dev/null 2>&1 || { back; err "Не удалось обновить правила"; }
    fi
    r=$(printf '%s' "$BODY" | $CTL modem wifiset)
    case "$r" in *'"ok"'*) ;; *) cmp -s $Z $RUN/zone.old || back ;; esac
    sync; out "$r"
  fi
  out "$(printf '%s' "$BODY" | $CTL modem ${QUERY_STRING#a=})" ;;

a=sig) # polled every second or two while an antenna is being aimed
  need; g=$(hl /api/device/signal); j=""; read -r l z < /proc/uptime; t=${l%%.*}
  for k in rsrp sinr rsrq rssi pci cell_id mode; do
    v=$(tag "$g" $k); j="$j\"$k\":\"$v\","
    case $k in rsrq|rssi) ;; *) l="$l ${v:--}" ;; esac
  done
  # the last minutes are kept in memory, so the chart survives a page reload
  [ -z "$g" ] || echo "$l" >> $RUN/sig
  [ $((t % 30)) -gt 2 ] || { $BB tail -n 400 $RUN/sig > $RUN/sig.$$ && mv $RUN/sig.$$ $RUN/sig; } 2>/dev/null
  out "{${j%,}}" ;;

a=sigh) # those points: uptime rsrp sinr pci cell mode
  need; l=$($BB tail -n 400 $RUN/sig 2>/dev/null | tr '\n' '|' | tr -cd '0-9.| -'); read -r u z < /proc/uptime
  out "{\"up\":$u,\"l\":\"$l\"}" ;;

a=mon) # polled every two seconds while the page is open
  need; [ -x /data/monitor.sh ] || err "Обновите страницу установщиком с компьютера"
  o=1; [ "$(cat $DATA/monitor 2>/dev/null)" = 0 ] && o=0
  out "{\"on\":$o,\"s\":\"$(/data/monitor.sh sample)\"}" ;;

a=monx) need; out "$(/data/monitor.sh more)" ;;

a=monh|a=mond) # history: lines of the same counters
  need; f=/var/mon/${QUERY_STRING#a=mon}
  out "{\"l\":\"$(cat $f 2>/dev/null | tr '\n' '|' | tr -cd '0-9.| -')\"}" ;;

a=monset)
  csrf; v=$(arg on); case "$v" in 0|1) ;; *) err "Неверная настройка" ;; esac
  lock; echo $v > $DATA/monitor; sync; [ $v = 1 ] || rm -rf /var/mon
  out '{"ok":1}' ;;

a=simop) # the name on the SIM card: a virtual operator has the network code of its host
  need
  if [ ! -s $RUN/spn ]; then
    at 'AT^SPN=0' | sed -n 's/^^SPN:[^"]*"\([^"]*\)".*/\1/p' | head -n 1 | tr -cd 'A-Za-z0-9 ._-' > $RUN/spn
    [ -s $RUN/spn ] || at 'AT+CIMI' | sed -n 's/^\([0-9]\{5\}\)[0-9]*$/\1/p' | head -n 1 > $RUN/spn
  fi
  out "{\"op\":\"$(cat $RUN/spn)\"}" ;;

a=at)
  csrf; [ -x $CTL ] || err "Программа b315ctl не установлена"
  out "$(printf '%s' "$BODY" | $CTL at)" ;;

a=ping)
  csrf; [ -x $CTL ] || err "Программа b315ctl не установлена"
  export SSL_CERT_FILE=/online/b315/ca.crt
  out "$(printf '%s' "$BODY" | $BB timeout -t 25 $CTL ping)" ;;

a=vpn)
  need; [ -x $CTL ] || out '{"none":1}'
  out "$($CTL state)" ;;

a=vpnset|a=vpnadd|a=vpnedit|a=vpndel)
  csrf; [ -x $CTL ] || err "Раздел VPN не установлен"
  lock; r=$(printf '%s' "$BODY" | $CTL ${QUERY_STRING#a=vpn})
  case "$r" in '{"err"'*) out "$r" ;; esac
  u=apply; [ $QUERY_STRING = a=vpnadd ] && u=update; case "$r" in *'"fetch":true'*) u=update ;; esac
  ( /data/vpn.sh $u ) < /dev/null > /dev/null 2>&1 &
  out "$r" ;;

a=vpncheck)
  csrf; /data/vpn.sh check < /dev/null > /dev/null 2>&1 &
  out '{"ok":1}' ;;

a=vpnupdate)
  csrf; /data/vpn.sh update < /dev/null > /dev/null 2>&1 &
  out '{"ok":1}' ;;

a=usb)
  need
  o=0; [ "$(cat $DATA/usb 2>/dev/null)" = 1 ] && o=1
  r=0; [ -n "$($BB pgrep -f '^/o[pb]t/sbin/smbd ')" ] && r=1
  s=0; [ -s $DATA/smbpasswd ] && s=1
  l=$($BB df -k | awk '{if(NF==1){getline x; $0=$0" "x} if($6 ~ /^\/mnt\/usb\/[a-z0-9]+$/){n=$6; sub(/.*\//,"",n); printf "%s{\"dev\":\"%s\",\"size\":%d,\"free\":%d,\"ro\":%d}",(c++?",":""),n,$2,$4,(index(ro," " n " ")>0)}}' ro=" $(awk '$2 ~ /^\/mnt\/usb\// && $4 ~ /^ro(,|$)/ {n=$2; sub(/.*\//,"",n); printf "%s ",n}' /proc/mounts)")
  p=$(ls /dev/block/sd* 2>/dev/null | head -n 1); [ -n "$p" ] && p=1 || p=0
  h=0; [ -x /online/opt/sbin/smbd ] && h=1
  out "{\"have\":$h,\"on\":$o,\"run\":$r,\"pw\":$s,\"plugged\":$p,\"ip\":\"$ROUTER\",\"disks\":[$l]}" ;;

a=usbset)
  csrf; v=$(arg on); case "$v" in 0|1) ;; *) err "Неверная настройка" ;; esac
  [ $v = 0 ] || [ -x /online/opt/sbin/smbd ] || err "Samba не установлена"
  pw=$(arg pass)
  if [ -n "$pw" ]; then
    [ ${#pw} -ge 4 ] || err "Пароль диска: от 4 символов"
    [ ${#pw} -le 128 ] || err "Слишком длинный пароль"
    printf '%s\n' "$pw" | /data/usb_share.sh passwd || err "Не удалось сохранить пароль"
  fi
  [ $v = 0 ] || [ -s $DATA/smbpasswd ] || err "Задайте пароль диска"
  lock; echo $v > $DATA/usb; sync
  /data/usb_share.sh apply < /dev/null > /dev/null 2>&1
  out '{"ok":1}' ;;

a=ent)
  need; E=/var/entware
  [ -x /online/b315/ew/fuse2fs ] || out '{"none":1}'
  o=0; [ "$(cat $DATA/entware 2>/dev/null)" = 1 ] && o=1
  s=""; l=""; up=0; $BB grep -q ' /opt ' /proc/mounts && up=1
  if [ $up = 1 ]; then
    s=$($BB df -k /opt | awk 'END{printf ",\"size\":%d,\"free\":%d",$(NF-4),$(NF-2)}')
    # свои пакеты: базовые и поставленные ради других не показываем
    l=$(awk -F': ' 'FNR==NR{b[$1]=1;next} $1=="Package"{p=$2} $1=="Version"{v=$2} $1=="Status"&&$2~/ user installed$/&&!(p in b){gsub(/["\\]/,"",v); printf "%s{\"n\":\"%s\",\"v\":\"%s\"}",(c++?",":""),p,v}' /opt/etc/b315-base /opt/lib/opkg/status)
  fi
  z=$(printf '\001') # sed здесь не понимает \x01
  t() { cat $E/$1 2>/dev/null | $BB tail -c 3000 | tr '\t\n\r' ' \001 ' | tr -d '\000\002-\037' | sed 's/\\/\\\\/g; s/"/\\"/g' | sed "s/$z/\\\\n/g"; }
  n=0; [ -f /online/entware.ok ] && n=1
  out "{\"on\":$o,\"up\":$up,\"int\":$n,\"state\":\"$(t state | sed 's/\\n//g')\",\"error\":\"$(t error)\",\"job\":\"$(t job | sed 's/\\n//g')\",\"result\":\"$(t result | sed 's/\\n//g')\",\"log\":\"$(t log)\",\"pkgs\":[$l]$s}" ;;

a=places)
  need; [ -x /data/move.sh ] || out '{"none":1}'
  m=""; moving && m=$(cut -d' ' -f2-4 /var/move/job)
  k=""; for x in /sys/block/sd[a-z]; do # сами флешки, даже если не открываются
    [ -d $x ] || continue
    k="${k:+$k,}{\"dev\":\"${x##*/}\",\"size\":$(($(cat $x/size) / 2)),\"name\":\"$(cat $x/device/vendor $x/device/model 2>/dev/null | tr -cd 'A-Za-z0-9 ._-' | awk '{$1=$1; print}')\",\"parts\":$(ls -d $x/${x##*/}[0-9]* 2>/dev/null | $BB wc -l)}"
  done
  # флешка вставлена, но не подключена
  p=0; for x in /dev/block/sd[a-z]*; do [ -b "$x" ] && p=1; done
  [ -n "$m" ] || q=$($CTL part list)
  [ -n "$m" ] || w=$(/data/move.sh space | awk '{gsub(/[^A-Za-z0-9 -]/,"")} $1=="INT"{f=$2+0} $1=="USB"{u=(u?u ",":"") "{\"dev\":\"" $2 "\",\"free\":" $3+0 "}"} $1=="JUNK"{jk=$2+0} $1=="SIZE"{z=(z?z ",":"") "\"" $2 "\":" $3+0} $1=="AT"{i[$2]="{\"n\":\"" $2 "\",\"at\":\"" $3 "\",\"size\":" $4+0 "}"} END{for(k in i) l=(l?l ",":"") i[k]; printf ",\"free\":%d,\"total\":{%s},\"junk\":%d,\"usb\":[%s],\"items\":[%s]",f,z,jk,u,l}')
  [ -n "$m" ] || jf=$(/data/move.sh junk | tr -d '"\\\000-\011\013-\037' | awk '{printf "%s\"%s\"", (NR>1?",":""), $0}')
  out "{\"parts\":${q:-null},\"jf\":[$jf],\"disks\":[$k],\"pct\":\"$(head -n 1 /var/move/pct 2>/dev/null | tr -cd 0-9)\",\"plug\":$p,\"job\":\"$m\",\"result\":\"$(head -n 1 /var/move/result 2>/dev/null)\",\"error\":\"$(head -n 1 /var/move/error 2>/dev/null | tr -d '"\\')\"$w}" ;;

a=placemount)
  csrf; lock; /data/usb_share.sh mount < /dev/null > /dev/null 2>&1; out '{"ok":1}' ;;

a=move)
  csrf; n=$(arg name); t=$(arg to)
  w=$(arg what); case "$w" in ""|add|del|format) ;; *) err "Неизвестное действие" ;; esac
  if [ "$w" = format ]; then
    case "$n" in sd[a-z]) [ -d /sys/block/$n ] ;; *) false ;; esac || err "Флешка не найдена"
  else case "$n" in entware|xray|sing-box) ;; junk) [ "$w" = del ] || err "Неизвестное действие" ;; agh|usb) [ -n "$w" ] || err "Эта программа работает только из внутренней памяти"; [ $w = del ] || [ "$t" = int ] || err "Эта программа работает только из внутренней памяти" ;; *) err "Неизвестная программа" ;; esac; fi
  case "$w" in del|format) t=- ;; esac
  case "$t" in -) ;; ""|*[!a-z0-9]*) err "Неизвестное место" ;; esac
  [ -f /var/update/job ] && [ -d "/proc/$(cat /var/update/job)" ] && err "Дождитесь окончания обновления"
  moving && err "Дождитесь окончания переноса"
  [ -f /var/entware/job ] && err "Дождитесь окончания установки пакета"
  $BB mkdir -p /var/move; rm -f /var/move/result /var/move/error
  /data/move.sh job "$n" "$t" $w < /dev/null > /dev/null 2>&1 &
  out '{"ok":1}' ;;

a=entset)
  csrf; v=$(arg on); case "$v" in 0|1) ;; *) err "Неверная настройка" ;; esac
  moving && err "Дождитесь окончания переноса"
  [ -f /var/entware/job ] && err "Дождитесь окончания установки пакета"
  lock; echo $v > $DATA/entware; sync
  ( [ $v = 1 ] && [ ! -f /online/entware.ok ] && /data/usb_share.sh mount; /data/entware.sh apply; [ $v = 0 ] && /data/usb_share.sh apply ) < /dev/null > /dev/null 2>&1 &
  out '{"ok":1}' ;;

a=entpkg)
  csrf; c=$(arg act); p=$(arg pkg)
  case "$c" in
    install|remove) case "$p" in ""|-*|*[!A-Za-z0-9+._-]*) err "Неверное имя пакета" ;; esac ;;
    update|upgrade) p="" ;;
    *) err "Неизвестное действие" ;;
  esac
  [ "$c" = remove ] && $BB grep -qxF "$p" /opt/etc/b315-base && err "Это часть самой системы Entware"
  $BB grep -q ' /opt ' /proc/mounts || err "Сначала включите Entware"
  [ -f /var/entware/job ] && err "Дождитесь окончания предыдущей операции"
  echo "$c $p" > /var/entware/job; : > /var/entware/log
  /data/entware.sh job "$c" "$p" < /dev/null > /dev/null 2>&1 &
  out '{"ok":1}' ;;

a=entfind)
  csrf; q=$(arg q); case "$q" in ""|*[!A-Za-z0-9+._-]*) err "Поиск: латиница и цифры" ;; esac
  f=$($BB ls /opt/var/opkg-lists/* 2>/dev/null | head -n 1); [ -n "$f" ] || err "Сначала обновите список пакетов"
  if [ "$($BB hexdump -n 2 -v -e '1/1 "%02x"' $f)" = 1f8b ]; then g="$BB gzip -dc"; else g="$BB cat"; fi
  out "{\"list\":[$($g $f | awk -v q="$q" 'BEGIN{q=tolower(q)} function e(){if(p!=""&&(index(tolower(p),q)||index(tolower(d),q))){r=(tolower(p)==q?0:index(tolower(p),q)==1?1:index(tolower(p),q)?2:3); gsub(/["\\]/,"",d); gsub(/[\001-\037]/," ",d); if(k[r]++<40) o[r]=o[r] ",{\"n\":\"" p "\",\"v\":\"" v "\",\"d\":\"" substr(d,1,160) "\"}"} p="";d=""} /^Package: /{e();p=$2} /^Version: /{v=$2} /^Description: /{d=substr($0,14)} END{e(); s=o[0] o[1] o[2] o[3]; print substr(s,2)}')]}" ;;

a=usbeject)
  csrf; moving && err "Дождитесь окончания переноса"; [ -f /var/entware/job ] && err "Дождитесь окончания установки пакета"; d=$(arg dev); case "$d" in ""|*[!a-z0-9]*) err "Диск не найден" ;; esac
  lock; /data/usb_share.sh eject "$d" < /dev/null > /dev/null 2>&1 || err "Диск занят, попробуйте ещё раз"
  out '{"ok":1}' ;;

a=ttl)
  csrf; v=0
  case "$(arg on)" in
    0) ;;
    1) v=$(arg val); case "$v" in ""|0*|*[!0-9]*|????*) err "TTL: число от 1 до 255" ;; esac; [ $v -le 255 ] || err "TTL: число от 1 до 255" ;;
    *) err "Неверная настройка TTL" ;;
  esac
  lock; echo $v > $DATA/ttl; sync
  /data/firewall_web.sh apply > /dev/null 2>&1 || err "Не удалось обновить правила"
  out '{"ok":1}' ;;

a=agh)
  csrf; v=$(arg on); case "$v" in 0|1) ;; *) err "Неверная настройка фильтра" ;; esac
  [ $v = 0 ] || [ -x /online/agh/AdGuardHome ] || err "AdGuard Home не установлен"
  l=$(arg allow | tr -d '\r' | tr 'A-Z ,' 'a-z\n\n' | grep .)
  if [ -n "$l" ]; then
    b=$(printf '%s\n' "$l" | grep -vE '^([a-z0-9_]([a-z0-9_-]*[a-z0-9])?\.)+[a-z0-9-]+$' | head -n 1 | sed 's/[^a-z0-9._-]/?/g')
    [ -z "$b" ] || err "Неверное имя сайта: $b"
    printf '%s\n' "$l" > $DATA/agh_allow
  else rm -f $DATA/agh_allow; fi
  lock; echo $v > $DATA/agh; sync
  /data/extras.sh agh < /dev/null > /dev/null 2>&1
  out '{"ok":1}' ;;

a=update) # state of the updater
  need; U=/var/update; j=""
  [ -f $U/job ] && [ -d "/proc/$(cat $U/job)" ] && j=$(cat $U/step 2>/dev/null)
  c=$(cat $U/check 2>/dev/null); d=$(cat $DATA/update 2>/dev/null); case "$d" in 0|7|30) ;; *) d=30 ;; esac
  t=$(cat $DATA/update.time 2>/dev/null); [ -n "$t" ] || t=03:00
  out "{\"cur\":\"$(cat /online/b315/version 2>/dev/null)\",\"job\":\"$j\",\"days\":$d,\"time\":\"$t\",\"clock\":\"$($BB date +%H:%M)\",\"error\":\"$(cat $U/error 2>/dev/null)\",\"done\":\"$(cat $U/done 2>/dev/null)\",\"check\":${c:-null}}" ;;
a=updrun)
  csrf; w=$(arg what); case "$w" in check|install) ;; *) err "Неизвестное действие" ;; esac
  [ -x /data/update.sh ] && [ -x $CTL ] || err "Обновите страницу установщиком с компьютера"
  [ -f /var/update/job ] && [ -d "/proc/$(cat /var/update/job)" ] && err "Обновление уже идёт"
  $BB mkdir -p /var/update; echo "Начинаем" > /var/update/step; rm -f /var/update/error /var/update/done
  /data/update.sh $w < /dev/null > /dev/null 2>&1 &
  out '{"ok":1}' ;;
a=updauto)
  csrf; d=$(arg days); t=$(arg time)
  case "$d" in 0|7|30) ;; *) err "Неверный срок" ;; esac
  case "$t" in [01][0-9]:[0-5][0-9]|2[0-3]:[0-5][0-9]) ;; *) err "Время в виде 04:30" ;; esac
  echo $d > $DATA/update; echo $t > $DATA/update.time; sync
  out '{"ok":1}' ;;
a=autoreboot)
  csrf
  case "$(arg on)" in
    0) rm -f $DATA/reboot ;;
    1) v=$(arg time); case "$v" in [01][0-9]:[0-5][0-9]|2[0-3]:[0-5][0-9]) ;; *) err "Время в виде 04:30" ;; esac; echo $v > $DATA/reboot ;;
    *) err "Неверная настройка перезагрузки" ;;
  esac
  sync; out '{"ok":1}' ;;

a=wake)
  csrf; getmac
  $BB ether-wake -i br0 $MAC > /dev/null 2>&1 || err "Не удалось отправить сигнал"
  out '{"ok":1}' ;;

a=sip)
  csrf; v=$(arg on); case "$v" in 0|1) ;; *) err "Неверная настройка SIP" ;; esac
  lock; echo $v > $DATA/sip; sync
  /data/firewall_web.sh sip < /dev/null > /dev/null 2>&1 || err "Не удалось обновить правила"
  sleep 1; r=0; [ -n "$($BB pidof siproxd)" ] && r=1
  [ $r = $v ] || err "Не удалось переключить SIP"
  out '{"ok":1}' ;;

a=fwadd)
  csrf; k=$(arg k); [ -f $FW ] || : > $FW
  nm=$(arg name | head -n 1 | sed 's/[[:cntrl:]"\\]//g' | head -c 80)
  pr=$(arg proto)
  if [ "$k" = B ]; then
    m=$(arg mac); if [ -n "$m" ]; then getmac; m=$MAC; else m=-; fi
    dst=$(arg dst); if [ -n "$dst" ]; then isnet "$dst" || err "Адрес назначения: IP или подсеть, например 1.2.3.4 или 1.2.3.0/24"; else dst=-; fi
    case "$pr" in any|tcp|udp) ;; *) err "Неверный протокол" ;; esac
    po=$(arg port | tr '-' ':'); if [ -n "$po" ]; then isport "$po" || err "Порт от 1 до 65535 или диапазон, например 5000-5010"; else po=-; fi
    [ "$m$dst$po" != "---" ] || err "Укажите устройство, адрес или порт, иначе интернет закроется для всех"
    line="B $m $dst $pr $po"
  elif [ "$k" = F ]; then
    case "$pr" in both|tcp|udp) ;; *) err "Неверный протокол" ;; esac
    ep=$(arg port | tr '-' ':'); isport "$ep" || err "Внешний порт: от 1 до 65535 или диапазон, например 5000-5010"
    ip=$(arg ip); isip "$ip" && [ "${ip%.*}" = "$NET" ] && [ "$ip" != "$ROUTER" ] && [ "${ip##*.}" != 0 ] && [ "${ip##*.}" != 255 ] || err "Адрес устройства должен быть из сети $NET.x"
    ipt=$(arg iport); [ -n "$ipt" ] || ipt=$ep
    case "$ep" in *:*) [ "$ipt" = "$ep" ] || err "Для диапазона портов внутренний порт не меняется" ;; *) case "$ipt" in *:*) err "Внутренний порт должен быть один" ;; esac; isport "$ipt" || err "Неверный внутренний порт" ;; esac
    line="F $pr $ep $ip $ipt"
  elif [ "$k" = I ]; then
    ac=$(arg act); case "$ac" in allow|deny) ;; *) err "Неверное действие" ;; esac
    src=$(arg dst); if [ -n "$src" ]; then isnet "$src" || err "Откуда: IP или подсеть, например 1.2.3.4 или 1.2.3.0/24"; else src=-; fi
    case "$pr" in icmp|tcp|udp|both) ;; *) err "Неверный протокол" ;; esac
    po=$(arg port | tr '-' ':'); [ "$pr" = icmp ] && po=""
    if [ -n "$po" ]; then isport "$po" || err "Порт от 1 до 65535 или диапазон, например 5000-5010"; else po=-; fi
    if [ "$ac" = allow ] && [ "$pr" != icmp ]; then
      [ $po != - ] || err "Укажите порт: открыть все сразу нельзя"
      # router control and home services: never to the whole internet
      if [ $src = - ]; then
        for x in 21 22 23 53 80 137 138 139 443 445 5080 5353 5555 7895 7896; do
          [ $x -ge ${po%:*} ] && [ $x -le ${po#*:} ] && err "Порт $x служебный. Чтобы его открыть, укажите в поле «Откуда» адрес, с которого можно подключаться"
        done
      fi
    fi
    [ "$ac$src$po$pr" != "deny--both" ] || err "Укажите адрес или порт: всё остальное и так закрыто"
    line="I $ac $src $pr $po"
  else err "Неверный тип правила"; fi
  lock
  [ $(grep -c . $FW) -lt 32 ] || err "Можно создать не больше 32 правил"
  cut -d' ' -f2-6 $FW | grep -qxF -- "$line" && err "Такое правило уже есть"
  cp_=$(cat $FW)
  echo "$(rnd | cut -c1-8) $line $nm" >> $FW
  if ! /data/firewall_web.sh apply > /dev/null 2> $RUN/fwerr || [ -s $RUN/fwerr ]; then
    if [ -n "$cp_" ]; then printf '%s\n' "$cp_" > $FW; else : > $FW; fi
    /data/firewall_web.sh apply > /dev/null 2>&1; err "Роутер не принял правило"
  fi
  sync; out '{"ok":1}' ;;

a=fwdel)
  csrf; id=$(arg id); case "$id" in ""|*[!0-9a-f]*) err "Правило не найдено" ;; esac
  lock; [ -f $FW ] || err "Правило не найдено"
  grep -q "^$id " $FW || err "Правило не найдено"
  awk -v i="$id" '$1!=i' $FW > $FW.new && mv $FW.new $FW && sync
  /data/firewall_web.sh apply > /dev/null 2>&1 || err "Не удалось обновить правила"
  out '{"ok":1}' ;;

a=fix)
  csrf; getmac
  ip=$(arg ip); printf '%s\n' "$ip" | grep -qE '^[0-9]{1,3}(\.[0-9]{1,3}){3}$' || err "Неверный IP-адрес"
  o=${ip##*.}; s=$(conf Start); e=$(conf End); s=${s##*.}; e=${e##*.}
  [ "$(conf EnbSrv)" != 0 ] && [ -n "$e" ] || err "DHCP выключен, закреплять адреса некому"
  case "$o" in 0?*) err "Неверный IP-адрес" ;; esac
  [ "${ip%.*}" = "$NET" ] && [ "$o" -ge "$s" ] && [ "$o" -le "$e" ] || err "Адрес должен быть от $NET.$s до $NET.$e"
  lock; f=$RUN/new.$$
  statics | awk -v m="$MAC" '$1!=m' > $f
  grep -q " $(printf '%s' "$ip" | sed 's/\./\\./g')\$" $f && { rm -f $f; err "Этот адрес уже закреплён за другим устройством"; }
  [ $(grep -c . $f) -lt 10 ] || { rm -f $f; err "Можно закрепить не больше 10 адресов"; }
  echo "$MAC $ip" >> $f
  save_statics $f; r=$?; rm -f $f
  [ $r = 0 ] || err "Не удалось сохранить"
  out '{"ok":1}' ;;

a=unfix)
  csrf; getmac; lock; f=$RUN/new.$$
  statics | awk -v m="$MAC" '$1!=m' > $f
  save_statics $f; r=$?; rm -f $f
  [ $r = 0 ] || err "Не удалось сохранить"
  out '{"ok":1}' ;;

a=name)
  csrf; getmac; lock
  nm=$(arg name | head -n 1 | sed 's/[[:cntrl:]"\\]//g' | head -c 80)
  [ -f $NAMES ] || : > $NAMES
  awk -v m="$MAC" '$1!=m' $NAMES > $NAMES.new
  [ -n "$nm" ] && printf '%s %s\n' "$MAC" "$nm" >> $NAMES.new
  mv $NAMES.new $NAMES && sync
  out '{"ok":1}' ;;

*) err "Неизвестная команда" ;;
esac
