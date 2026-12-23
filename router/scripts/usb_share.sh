#!/system/bin/busybox sh
# USB drive sharing for B315s-22: Samba 4.13 and NTFS/exFAT drivers in /online/opt, built for the path /obt (/opt is for Entware).
#   /data/webui/usb = 1          sharing on
#   /data/webui/smbpasswd        password of the user "usb"
export PATH=/system/bin:/system/xbin:/app/bin:/bin:/sbin
BB=/system/bin/busybox
D=/data/webui
M=/mnt/usb
V=/var/smb
GONE=/var/usb_eject
where() { P=/opt; [ -f /online/opt/.obt ] && P=/obt; } # files of version 1.2 and older are built for /opt
where
DEVS="${DEVS:-/dev/block/sd[a-z] /dev/block/sd[a-z][0-9]*}"
on() { [ "$(cat $D/usb 2>/dev/null)" = 1 ] && [ -s $D/smbpasswd ]; }
# the VPN runs its core from the drive: keep it mounted even with sharing off
need() {
  on && return
  [ "$(cat $D/entware 2>/dev/null)" = 1 ] && [ -x /online/b315/ew/fuse2fs ] && [ ! -f /online/entware.ok ] && return
  [ -x /online/b315/xray ] && [ -x /online/b315/sing-box ] && return 1
  $BB grep -q '"url"' $D/vpn/conf.json 2>/dev/null
}
opt() {
  [ $P = /obt ] && [ "$($BB readlink /opt)" = /online/opt ] && $BB rm /opt
  [ -e $P ] || $BB ln -s /online/opt $P; $BB mkdir -p $M $V
}
smbpids() { $BB pgrep -f "^$P/sbin/smbd "; }
fstype() {
  h=$($BB dd if=$1 bs=512 count=1 2>/dev/null | $BB hexdump -v -e '1/1 "%02x"')
  case "$h" in
    ??????4e54465320202020*) echo ntfs ;;
    ??????4558464154202020*) echo exfat ;;
    *55aa) case "$($BB dd if=$1 bs=1 skip=54 count=36 2>/dev/null)" in *FAT12*|*FAT16*|*FAT32*) echo vfat ;; esac ;;
  esac
}
fatdirty() { # dirty bit in the boot sector: 0x41 for FAT32, 0x25 for FAT12/16
  h=$($BB dd if=$1 bs=1 skip=82 count=5 2>/dev/null); o=37; [ "$h" = FAT32 ] && o=65
  b=$($BB dd if=$1 bs=1 skip=$o count=1 2>/dev/null | $BB hexdump -v -e '1/1 "%u"')
  [ $((${b:-0} & 1)) = 1 ]
}
isro() { $BB awk -v m="$1" '$2==m && $4 ~ /^ro(,|$)/ {f=1} END{exit !f}' /proc/mounts; }
ntfs() { # $1 device, $2 folder
  l=/var/usb_ntfs.log
  $P/bin/ntfs-3g $1 $2 -o noatime,big_writes > $l 2>&1
  mounted $2 && ! isro $2 && return
  cat $l
  # hibernated Windows (or fast startup): writing would destroy its session, stay read-only
  if ! $BB grep -qiE 'hibernated' $l; then
    mounted $2 && $BB umount $2
    $P/bin/ntfsfix -d $1
    $P/bin/ntfs-3g $1 $2 -o noatime,big_writes
  fi
  mounted $2 || $P/bin/ntfs-3g $1 $2 -o ro,noatime
}
mounted() { $BB grep -q " $1 " /proc/mounts; }
drop() { $BB umount $1 2>/dev/null || $BB umount -l $1; $BB rmdir $1 2>/dev/null; }
attach() {
  for d in $DEVS; do
    [ -b $d ] || continue
    n=${d##*/}; m=$M/$n
    mounted $m && continue
    [ -f $GONE ] && $BB grep -q "^$n\$" $GONE && continue
    t=$(fstype $d); [ -n "$t" ] || continue
    $BB mkdir -p $m
    # the firmware mounts FAT itself: reuse that mount, never mount a disk twice
    w=$($BB awk -v n="$n" '{k=split($1,a,"/"); if(a[k]==n){print $2; exit}}' /proc/mounts)
    if [ -n "$w" ]; then $BB mount -o bind "$w" $m
    else case $t in
      vfat) # repair only if the drive was pulled out without ejecting
        fatdirty $d && $P/sbin/fsck.fat -a $d
        $BB mount -t vfat -o iocharset=utf8,shortname=mixed,noatime $d $m ;;
      ntfs) ntfs $d $m ;;
      exfat) $P/sbin/mount.exfat-fuse -o noatime $d $m ;;
    esac; fi > /var/usb_mount.log 2>&1
    mounted $m || $BB rmdir $m 2>/dev/null
  done
}
detach() { # unplugged disks
  for m in $M/*; do
    [ -d $m ] || continue; n=${m##*/}
    [ -b /dev/block/$n ] && continue
    [ "$(cat /var/entware/disk 2>/dev/null)" = $m ] && /data/entware.sh lost
    drop $m
  done
  [ -f $GONE ] && while read -r n; do [ -b /dev/block/$n ] && echo $n; done < $GONE > $GONE.n && $BB mv $GONE.n $GONE
}
start() {
  [ -n "$(smbpids)" ] && return
  ip=$($BB ip addr show br0 | $BB sed -n 's/^ *inet \([0-9.]*\)\..*/\1/p' | $BB head -n 1)
  [ -n "$ip" ] || return
  $BB sed "s/@NET@/$ip/" $P/etc/smb.conf > $V/smb.conf
  $P/sbin/smbd -D -s $V/smb.conf < /dev/null > /dev/null 2>&1
}
stop() { for p in $(smbpids); do kill $p; done; $BB sleep 1; for p in $(smbpids); do kill -9 $p; done; }
case "$1" in
  apply) opt; stop; if need; then $BB rm -f $GONE; attach; on && start; else [ -f /var/entware/disk ] && /data/entware.sh halt; sync; for m in $M/*; do [ -d $m ] && drop $m; done; fi; exit 0 ;;
  mount) opt; $BB rm -f $GONE; attach ;; # for the installer
  passwd) # new password on stdin
    opt; read -r p; $BB sed "s/@NET@/127.0.0/" $P/etc/smb.conf > $V/smb.conf
    (echo "$p"; echo "$p") | $P/bin/smbpasswd -c $V/smb.conf -a -s usb > /dev/null 2>&1 ;;
  eject)
    n=$2; [ -d $M/$n ] || exit 1
    [ -d $M/$n/b315 ] && [ -x /data/vpn.sh ] && /data/vpn.sh stop
    echo $n >> $GONE
    [ "$(cat /var/entware/disk 2>/dev/null)" = $M/$n ] && /data/entware.sh halt
    r=0; [ -n "$(smbpids)" ] && r=1
    stop; sync
    w=$($BB awk -v n="$n" -v m="$M/$n" '{k=split($1,a,"/"); if(a[k]==n && $2!=m){print $2; exit}}' /proc/mounts)
    $BB umount $M/$n; [ -n "$w" ] && $BB umount "$w"
    $BB rmdir $M/$n 2>/dev/null; [ $r = 1 ] && start
    ! $BB grep -qE "/$n " /proc/mounts ;;
  watch)
    while true; do
      where
      if need; then opt; detach; attach; fi
      if on; then start; elif [ -n "$(smbpids)" ]; then stop; fi
      $BB sleep 10
    done ;;
esac
