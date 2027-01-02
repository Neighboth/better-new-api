#!/bin/sh
set -eu
mountpoint -q /proc || mount -t proc proc /proc
mountpoint -q /sys || mount -t sysfs sysfs /sys
mountpoint -q /dev || mount -t devtmpfs devtmpfs /dev
mkdir -p /dev/pts /run /root /workspace/.tmp
mountpoint -q /dev/pts || mount -t devpts devpts /dev/pts
mount -t tmpfs -o mode=755,size=16m tmpfs /run
hostname sandbox
resize2fs /dev/vda >/dev/null 2>&1
if [ -b /dev/vdb ]; then
  mkswap /dev/vdb >/dev/null 2>&1
  swapon /dev/vdb
fi
ip link set lo up
modprobe virtio_net
for path in /sys/class/net/*; do
  interface="${path##*/}"
  [ "$interface" = lo ] && continue
  ip link set "$interface" up
  ip address add 10.0.2.15/24 dev "$interface"
  ip route add default via 10.0.2.2 dev "$interface"
  break
done
printf 'nameserver 10.0.2.3\n' > /etc/resolv.conf
modprobe virtio_console
i=0
while [ ! -e /dev/virtio-ports/new-api.control ]; do
  mkdir -p /dev/virtio-ports
  for port in /sys/class/virtio-ports/*; do
    [ -f "$port/name" ] || continue
    if [ "$(cat "$port/name")" = new-api.control ]; then
      ln -sf "/dev/${port##*/}" /dev/virtio-ports/new-api.control
    fi
  done
  [ "$i" -lt 100 ] || /bin/busybox poweroff -f
  sleep 0.1
  i=$((i+1))
done
set +e
/sandbox-worker --playground-vm-guest
sync
/bin/busybox poweroff -f
