#!/bin/sh
# /data/hacks/init/hacks.sh - boot-time + manual control.
HACKS=/data/hacks
LOG=$HACKS/var/boot.log
ADBLOCK_HOSTS=$HACKS/etc/adblock-hosts
DNSMASQ_CONF=/data/dnsmasq.conf
MARKER="# --- orbic hacks adblock block ---"
mkdir -p "$HACKS/var" "$HACKS/etc"
log() { echo "$(date -Iseconds) $*" >> "$LOG"; }

# dropbear SSH
start_dropbear() {
  [ -f "$HACKS/var/dropbear.pid" ] && kill -0 "$(cat $HACKS/var/dropbear.pid)" 2>/dev/null && return 0
  "$HACKS/bin/dropbear" \
    -r "$HACKS/etc/dropbear/dropbear_ed25519_host_key" \
    -r "$HACKS/etc/dropbear/dropbear_rsa_host_key" \
    -s -p 22 -P "$HACKS/var/dropbear.pid" -E 2>>"$LOG" &
  log "dropbear started"
}
stop_dropbear() {
  [ -f "$HACKS/var/dropbear.pid" ] && kill "$(cat $HACKS/var/dropbear.pid)" 2>/dev/null
  rm -f "$HACKS/var/dropbear.pid"
}

# idled -> screensaver
start_idled() {
  [ -f "$HACKS/var/idled.pid" ] && kill -0 "$(cat $HACKS/var/idled.pid)" 2>/dev/null && return 0
  "$HACKS/bin/orbic-idled" --idle=60 >/dev/null 2>>"$LOG" &
  echo $! > "$HACKS/var/idled.pid"
  log "idled started pid=$!"
}
stop_idled() {
  [ -f "$HACKS/var/idled.pid" ] && kill "$(cat $HACKS/var/idled.pid)" 2>/dev/null
  rm -f "$HACKS/var/idled.pid"
}

# orbix-api: new admin backend
start_orbix_api() {
  [ -f "$HACKS/var/orbix-api.pid" ] && kill -0 "$(cat $HACKS/var/orbix-api.pid)" 2>/dev/null && return 0
  "$HACKS/bin/orbix-api" -addr :8080 -root "$HACKS/web" \
    >>"$HACKS/var/orbix-api.log" 2>&1 &
  echo $! > "$HACKS/var/orbix-api.pid"
  log "orbix-api started pid=$!"
}
stop_orbix_api() {
  [ -f "$HACKS/var/orbix-api.pid" ] && kill "$(cat $HACKS/var/orbix-api.pid)" 2>/dev/null
  rm -f "$HACKS/var/orbix-api.pid"
}

# DNS adblock
ensure_adblock_hosts() {
  [ -e "$ADBLOCK_HOSTS" ] && return
  cat > "$ADBLOCK_HOSTS" <<'HDR'
# DNS ad-block hosts file (loaded by dnsmasq via addn-hosts).
# Format: "0.0.0.0 hostname.example.com", one per line.
# After editing, run: /data/hacks/init/hacks.sh adblock-reload
# Empty file = nothing blocked (default).
HDR
  chmod 644 "$ADBLOCK_HOSTS"
}
ensure_dnsmasq_hook() {
  grep -qF "$MARKER" "$DNSMASQ_CONF" 2>/dev/null && return 0
  { echo; echo "$MARKER"; echo "addn-hosts=$ADBLOCK_HOSTS"; } >> "$DNSMASQ_CONF"
  log "added dnsmasq adblock hook"
}
adblock_reload() {
  ensure_adblock_hosts; ensure_dnsmasq_hook
  local PID; PID=$(cat /data/dnsmasq.pid 2>/dev/null)
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    kill -HUP "$PID"; echo "dnsmasq reloaded (pid=$PID)"
  else
    echo "dnsmasq not running (no pid at /data/dnsmasq.pid)"
  fi
}

case "$1" in
  start|"")
    start_dropbear
    start_orbix_api
    ensure_adblock_hosts; ensure_dnsmasq_hook
    start_idled
    ;;
  stop)    stop_idled; stop_orbix_api; stop_dropbear ;;
  restart) $0 stop; sleep 1; $0 start ;;
  status)
    for svc in dropbear idled orbix-api; do
      pidf="$HACKS/var/${svc}.pid"
      if [ -f "$pidf" ] && kill -0 "$(cat $pidf)" 2>/dev/null; then
        echo "$svc: running (pid $(cat $pidf))"
      else
        echo "$svc: stopped"
      fi
    done
    if grep -qF "$MARKER" "$DNSMASQ_CONF" 2>/dev/null; then
      lines=$(grep -cvE '^(#|$)' "$ADBLOCK_HOSTS" 2>/dev/null)
      echo "adblock: hooked, ${lines:-0} active entries"
    else
      echo "adblock: not hooked"
    fi ;;
  adblock-reload) adblock_reload ;;
  *) echo "usage: $0 {start|stop|restart|status|adblock-reload}" >&2; exit 1 ;;
esac
