#!/bin/sh
set -eu
mkdir -p /run/dbus
dbus-daemon --system --fork
warp-svc &
daemon=$!
relay=''
trap 'kill "$daemon" ${relay:+"$relay"} 2>/dev/null || true' EXIT INT TERM
i=0
until warp-cli --accept-tos status >/dev/null 2>&1; do
    kill -0 "$daemon"
    i=$((i + 1))
    [ "$i" -lt 60 ] || exit 1
    sleep 1
done
if ! warp-cli --accept-tos registration show >/dev/null 2>&1; then
    warp-cli --accept-tos registration new
fi
warp-cli --accept-tos mode proxy
warp-cli --accept-tos proxy port 40000
warp-cli --accept-tos tunnel protocol set MASQUE
warp-cli --accept-tos connect
# The official daemon binds SOCKS to loopback. Publish only the dedicated
# relay port, and bind its host mapping to 127.0.0.1 in Compose.
socat TCP-LISTEN:40001,bind=0.0.0.0,reuseaddr,fork TCP:127.0.0.1:40000 &
relay=$!
wait "$daemon"
