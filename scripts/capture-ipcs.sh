#!/bin/sh
# capture-ipcs.sh -- run this ON THE DEVICE.
# Re-enables the LD_PRELOAD trace wrapper, waits while you drive goahead
# via its stock UI, dumps the log, and disables goahead again.
#
# How to invoke from the host:
#   ip netns exec rc400 ssh -i /root/.ssh/rc400l-proxy root@192.168.1.1 \
#     "sh -s" < /home/master/orbix/scripts/capture-ipcs.sh > /tmp/ipcs.log
#
# Then paste the contents of /tmp/ipcs.log back to me.

set -e
HACKS=/data/hacks
LOG=/tmp/ipcs_trace.log

# 1. Make sure the LD_PRELOAD wrapper is live.
if [ -f "$HACKS/var/goahead.wrapper.bak" ]; then
  cp "$HACKS/var/goahead.wrapper.bak" /usr/bin/goahead
  chmod +x /usr/bin/goahead
  echo "wrapper restored from backup"
else
  # First-ever run: our hacks.sh never disabled goahead, so the wrapper
  # is already in place. No-op.
  echo "wrapper already in place"
fi

# 2. Clear the log and respawn goahead under LD_PRELOAD.
: > "$LOG"
pkill -9 goahead 2>/dev/null || true
sleep 3

# 3. Instruct the user what to drive in the browser.
cat >&2 <<'MSG'
Trace is live. In a browser at http://192.168.1.1/ (admin / laundryday):
  - APN profiles page: Add a profile, Edit it, Delete it
  - WiFi station mode page: trigger a Scan (ideally with multiple APs in range)
  - Any page that shows cell network info (triggers GetWirelessNetworkInfo)
Press Enter here when done.
MSG
read -r _

# 4. Disable goahead again.
"$HACKS/init/hacks.sh" start >&2 2>&1 | tail -3

# 5. Dump the log to stdout so the SSH redirect captures it.
echo "=== ipcs_trace.log ==="
cat "$LOG"
echo "=== end ==="
