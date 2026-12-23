#!/system/bin/busybox sh
# Telnet and ADB access for B315s-22; settings: /data/webui/access ("off|pass 0|1")
export PATH=/bin:/sbin:/app/bin:/system/sbin:/system/bin:/system/xbin
export LD_LIBRARY_PATH=/app/lib:/system/lib
BB=/system/bin/busybox
D=/data/webui
MARK=/data/userdata/webui.mark
P=$D/etc_passwd
L=/var/telnet_login.sh
# after a factory reset /data/userdata is recreated: forget the page password too
if [ "$1" = boot ] && [ -s $D/access ] && [ ! -f $MARK ]; then
  rm -f $D/access $D/passwd
  exit 0
fi
[ -s $D/access ] || exit 0
read -r t a < $D/access
stop() { for p in $($BB pgrep -f "$1"); do [ "$p" != "$$" ] && kill $p; done; }
stop '^busybox telnetd '
if [ "$t" = pass ] && read -r salt h < $D/passwd; then
  case "$h" in '$6$'*)
    $BB umount /system/etc/passwd 2>/dev/null
    echo "root:$h:0:0:root:/data/root-home:/bin/sh" > $P
    chmod 644 $P
    [ -d /data/root-home ] || mkdir /data/root-home
    echo '#!/system/bin/busybox sh' > $L
    echo 'exec /system/bin/busybox login -p' >> $L
    chmod 755 $L
    # never start telnet if the password file is not in place
    if $BB mount -o bind $P /system/etc/passwd && $BB grep -qF "$h" /etc/passwd; then
      $BB sleep 1
      busybox telnetd -l $L < /dev/null > /dev/null 2>&1
    fi ;;
  esac
fi
if [ "$a" = 1 ]; then
  $BB pidof adbd > /dev/null || { adbd < /dev/null > /dev/null 2>&1 & }
else
  for p in $($BB pidof adbd); do kill $p; done
fi
