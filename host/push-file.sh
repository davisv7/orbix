#!/usr/bin/env bash
# Push a file from this box into the RC400L via the port-24 root shell.
# Uses wget on the device; serves temporarily from a port-forwarded listener.
# Usage: push-file.sh <local-path> <device-path>
set -euo pipefail
LOCAL="$1"; REMOTE="$2"
NAME=$(basename "$LOCAL")
# Use python to serve one file from a temp dir on the host side, inside netns
TMPDIR=$(mktemp -d)
cp -f "$LOCAL" "$TMPDIR/$NAME"
# Device sees us at 192.168.1.2 (host IP in netns). Serve on a random port.
PORT=$((20000 + RANDOM % 10000))
cd "$TMPDIR"
ip netns exec rc400 python3 -m http.server --bind 192.168.1.2 "$PORT" >/dev/null 2>&1 &
SERVER_PID=$!
sleep 0.4
# Make the device wget it
printf 'cd /tmp && wget -q http://192.168.1.2:%s/%s -O %s && install -m 755 %s %s && echo DONE-$? && rm -f %s\nexit\n' \
  "$PORT" "$NAME" "$NAME" "$NAME" "$REMOTE" "$NAME" \
  | ip netns exec rc400 nc -w 30 192.168.1.1 24
kill $SERVER_PID 2>/dev/null || true
rm -rf "$TMPDIR"
