#!/system/bin/busybox sh
# Update of the page, the services and b315ctl from GitHub releases. Not a service.
#   check | install   in the background, the state is in /var/update
#   auto              by the schedule: /data/webui/update = days, 0 - never, no file - 30;
#                     called by extras.sh at the time from /data/webui/update.time
# b315ctl checks the signature. If the new version does not answer, the old one is put back.
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
export SSL_CERT_FILE=/online/b315/ca.crt
BB=/system/bin/busybox
for a in awk cat cmp cp date grep gzip head mkdir mv nc rm rmdir sed sleep tar timeout tr; do eval "$a() { $BB $a \"\$@\"; }"; done
U=/var/update
UP=/online/b315up
L=/online/b315
D=/data/webui
H=/app/webroot/httpd_root
step() { echo "$1" > $U/step; }
bad() { echo "$1" | tr -d '"\\' > $U/error; rm -rf $UP; rm -f $U/job $U/step; exit 1; }
begin() {
  mkdir -p $U
  [ -f $U/job ] && [ -d "/proc/$(cat $U/job)" ] && exit 1
  echo $$ > $U/job; rm -f $U/error $U/done
}
check() {
  step "Проверяем обновления"
  r=$($L/b315ctl upgrade check 2>/dev/null)
  case "$r" in
    '{"err":'*) bad "$(echo "$r" | sed 's/^{"err":"//; s/"}$//')" ;;
    '{'*'"newer":'*) echo "$r" > $U/check; date +%s > $D/update.last ;;
    *) bad "Проверка обновлений не сработала" ;;
  esac
}
page() { # path: ask the web server as a browser does
  ip=$($BB ip addr show br0 | sed -n 's/^ *inet \([0-9.]*\).*/\1/p' | head -n 1)
  $BB printf "GET $1 HTTP/1.0\r\nHost: $ip:5080\r\n\r\n" | timeout -t 10 $BB nc $ip 5080 2>/dev/null
}
alive() {
  for i in 1 2 3 4; do
    if page '/cgi-bin/api.cgi?a=hello' | grep -q '"csrf"' && page / | grep -q '</html>' && $L/b315ctl shell > /dev/null 2>&1; then return 0; fi
    sleep 3
  done
  return 1
}
base() { $BB sh $UP/install.sh base "$1" 2>&1 | $BB tail -n 1; }
install() {
  old=$(cat $L/version 2>/dev/null)
  [ -f /var/move/job ] && [ -d "/proc/$(cut1 /var/move/job)" ] && bad "Дождитесь окончания переноса программ"
  [ -f /var/entware/job ] && bad "Дождитесь окончания установки пакета"
  [ "$($BB df -k /online | $BB tail -n 1 | awk '{print $(NF-2)}')" -gt 22000 ] || bad "Для обновления нужно 22 МБ свободной внутренней памяти"
  rm -rf $UP; mkdir -p $UP
  step "Скачиваем обновление"
  r=$($L/b315ctl upgrade get $UP/r.tgz 2>/dev/null)
  case "$r" in "OK "*) v=${r#OK } ;; "ERR "*) bad "${r#ERR }" ;; *) bad "Загрузка не сработала" ;; esac
  gzip -dc $UP/r.tgz | tar x -C $UP -f - && rm $UP/r.tgz && [ -s $UP/install.sh ] && [ -s $UP/base/api.cgi ] || bad "Архив не распаковался. Ничего не изменено"
  # the present version, in the form install.sh takes; a file it did not have stays new
  cp -r $UP/base $UP/old || bad "Не хватило места для обновления"
  for f in $UP/old/*.sh; do s=/data/${f##*/}; [ -f $s ] && { cp $s $f || bad "Не хватило места для обновления"; }; done
  cp $L/b315ctl $L/ca.crt $H/index.html $H/cgi-bin/api.cgi $UP/old/ || bad "Не хватило места для обновления"
  for f in changelog.txt changelog.en.txt en.html; do rm -f $UP/old/$f; [ -f $H/$f ] && { cp $H/$f $UP/old/ || bad "Не хватило места для обновления"; }; done
  step "Устанавливаем версию $v"
  r=$(base $v)
  if [ "$r" = OK ] && alive; then
    rm -rf $UP $U/check; echo "$v" > $U/done; rm -f $U/job $U/step; exit 0
  fi
  case "$r" in OK) why="Новая версия не заработала" ;; "ERR "*) why="${r#ERR }" ;; *) why="Установка прервалась" ;; esac
  step "Возвращаем прежнюю версию"
  rm -rf $UP/base; mv $UP/old $UP/base
  [ "$(base "$old")" = OK ] && alive && bad "$why. Возвращена прежняя версия $old"
  bad "$why, и прежняя версия не вернулась. Запустите установщик с компьютера"
}
cut1() { $BB cut -d' ' -f1 "$1"; }
case "$1" in
  check|install) # install.sh replaces this file: work from a copy
    mkdir -p $U; cp "$0" $U/run.sh && exec $BB sh $U/run.sh "run-$1" ;;
  run-check) begin; check; rm -f $U/job $U/step ;;
  run-install) begin; install ;;
  auto)
    n=$(cat $D/update 2>/dev/null); case "$n" in 0) exit 0 ;; 7|30) ;; *) n=30 ;; esac
    t=$(cat $D/update.last 2>/dev/null); case "$t" in ""|*[!0-9]*) t=0 ;; esac
    now=$(date +%s); [ "$(date +%Y)" -ge 2026 ] || exit 0
    [ $t -gt $now ] || [ $((now - t)) -ge $((n * 86400 - 43200)) ] || exit 0
    mkdir -p $U; cp "$0" $U/run.sh && exec $BB sh $U/run.sh run-auto ;;
  run-auto)
    begin; check
    if grep -q '"newer":true' $U/check && grep -q '"full":false' $U/check; then install; fi
    rm -f $U/job $U/step ;;
esac
