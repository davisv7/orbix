#!/bin/sh
# /data/hacks/init/hacks.sh - boot-time + manual control.
HACKS=/data/hacks
LOG=$HACKS/var/boot.log
ADBLOCK_HOSTS=$HACKS/etc/adblock-hosts
DNSMASQ_CONF=/data/dnsmasq.conf
MARKER="# --- orbic hacks adblock block ---"
mkdir -p "$HACKS/var" "$HACKS/etc"
log() { echo "$(date -Iseconds) $*" >> "$LOG"; }

# True iff <pidfile> names a pid that is alive AND whose /proc/<pid>/comm
# matches <name>. Guards against pidfile survival across reboots where the
# recorded PID has been recycled by some other process.
is_alive() {
  local pidf="$1" name="$2" pid
  [ -f "$pidf" ] || return 1
  pid=$(cat "$pidf" 2>/dev/null)
  [ -n "$pid" ] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  [ "$(cat /proc/$pid/comm 2>/dev/null)" = "$name" ]
}

# dropbear SSH
start_dropbear() {
  is_alive "$HACKS/var/dropbear.pid" dropbear && return 0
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

# orbix-schedule -> wifi schedule enforcer
start_schedule() {
  is_alive "$HACKS/var/schedule.pid" orbix-schedule && return 0
  [ -x "$HACKS/bin/orbix-schedule" ] || return 0
  "$HACKS/bin/orbix-schedule" >>"$HACKS/var/schedule.log" 2>&1 &
  echo $! > "$HACKS/var/schedule.pid"
  log "orbix-schedule started pid=$!"
}
stop_schedule() {
  [ -f "$HACKS/var/schedule.pid" ] && kill "$(cat $HACKS/var/schedule.pid)" 2>/dev/null
  rm -f "$HACKS/var/schedule.pid"
}

# idled -> screensaver
start_idled() {
  is_alive "$HACKS/var/idled.pid" orbic-idled && return 0
  "$HACKS/bin/orbic-idled" --idle=60 >/dev/null 2>>"$LOG" &
  echo $! > "$HACKS/var/idled.pid"
  log "idled started pid=$!"
}
stop_idled() {
  [ -f "$HACKS/var/idled.pid" ] && kill "$(cat $HACKS/var/idled.pid)" 2>/dev/null
  rm -f "$HACKS/var/idled.pid"
}

# goahead: stock web admin at :80. All 13 formerly-goahead-backed endpoints
# are native in orbix-api; the stock daemon is dead weight. cpe_daemon
# supervises /usr/bin/goahead (already a shell wrapper from the LD_PRELOAD
# tracing scheme), so a plain kill respawns. Swap the wrapper to a no-op
# and the respawn loop winds down on its own.
GOAHEAD_WRAPPER=/usr/bin/goahead
GOAHEAD_NOOP_MARKER="# noop-goahead (orbix hacks)"
stop_goahead() {
  if ! grep -qF "$GOAHEAD_NOOP_MARKER" "$GOAHEAD_WRAPPER" 2>/dev/null; then
    cp "$GOAHEAD_WRAPPER" "$HACKS/var/goahead.wrapper.bak" 2>/dev/null
    cat > "$GOAHEAD_WRAPPER" <<EOS
#!/bin/sh
$GOAHEAD_NOOP_MARKER
exit 0
EOS
    chmod +x "$GOAHEAD_WRAPPER"
    log "goahead wrapper swapped to no-op (backup at var/goahead.wrapper.bak)"
  fi
  pkill -9 goahead 2>/dev/null
}
start_goahead() {
  if [ -f "$HACKS/var/goahead.wrapper.bak" ]; then
    cp "$HACKS/var/goahead.wrapper.bak" "$GOAHEAD_WRAPPER"
    chmod +x "$GOAHEAD_WRAPPER"
    log "goahead wrapper restored from backup"
  fi
}

# orbix-api
start_orbix_api() {
  is_alive "$HACKS/var/orbix-api.pid" orbix-api && return 0
  "$HACKS/bin/orbix-api" -addr :80 -root "$HACKS/web" \
    >>"$HACKS/var/orbix-api.log" 2>&1 &
  echo $! > "$HACKS/var/orbix-api.pid"
  log "orbix-api started pid=$!"
}
stop_orbix_api() {
  [ -f "$HACKS/var/orbix-api.pid" ] && kill "$(cat $HACKS/var/orbix-api.pid)" 2>/dev/null
  rm -f "$HACKS/var/orbix-api.pid"
}

# WireGuard: in-kernel module (wireguard.ko + udp_tunnel.ko + ip6_udp_tunnel.ko)
# plus wg + ip static binaries. wg0.conf is read with wg-quick-style parsing.
start_wireguard() {
  # load modules if not already loaded (safe to re-run)
  lsmod | grep -q "^udp_tunnel " || insmod "$HACKS/kmod/udp_tunnel.ko" 2>>"$LOG"
  lsmod | grep -q "^ip6_udp_tunnel " || insmod "$HACKS/kmod/ip6_udp_tunnel.ko" 2>>"$LOG"
  lsmod | grep -q "^wireguard " || insmod "$HACKS/kmod/wireguard.ko" 2>>"$LOG"
  log "wireguard modules loaded"

  CONF="$HACKS/etc/wg/wg0.conf"
  [ -f "$CONF" ] || { log "no wg0.conf, skipping iface setup"; return 0; }

  # bring up wg0 if missing
  if ! "$HACKS/bin/ip" link show wg0 >/dev/null 2>&1; then
    "$HACKS/bin/ip" link add dev wg0 type wireguard 2>>"$LOG"
    log "wg0 interface created"
  fi

  # parse the [Interface] section for PrivateKey / ListenPort / Address
  PRIVKEY=$(awk -F= '/^[[:space:]]*PrivateKey[[:space:]]*=/ {gsub(/ /,"",$2); print $2}' "$CONF" | head -1)
  LISTEN=$(awk -F= '/^[[:space:]]*ListenPort[[:space:]]*=/ {gsub(/ /,"",$2); print $2}' "$CONF" | head -1)
  ADDR=$(awk -F= '/^[[:space:]]*Address[[:space:]]*=/ {gsub(/ /,"",$2); print $2}' "$CONF" | head -1)

  if [ -n "$PRIVKEY" ]; then
    # write ephemeral key file (wg set expects a file path)
    PKFILE="$HACKS/var/wg-priv.$$"
    printf '%s' "$PRIVKEY" > "$PKFILE"
    chmod 600 "$PKFILE"
    "$HACKS/bin/wg" set wg0 private-key "$PKFILE" 2>>"$LOG"
    rm -f "$PKFILE"
  fi
  [ -n "$LISTEN" ] && "$HACKS/bin/wg" set wg0 listen-port "$LISTEN" 2>>"$LOG"
  if [ -n "$ADDR" ]; then
    "$HACKS/bin/ip" addr add "$ADDR" dev wg0 2>/dev/null
  fi
  "$HACKS/bin/ip" link set wg0 up 2>>"$LOG"

  # peers: each [Peer] block has PublicKey, (opt) PresharedKey, (opt) Endpoint,
  # AllowedIPs, (opt) PersistentKeepalive. Parse with awk.
  awk '
    BEGIN {in_peer = 0; pk=""; psk=""; ep=""; aip=""; keep=""}
    /^\s*\[Peer\]\s*$/ {
      if (in_peer && pk) print pk"|"psk"|"ep"|"aip"|"keep
      in_peer=1; pk=""; psk=""; ep=""; aip=""; keep="";
      next
    }
    /^\s*\[/ {
      if (in_peer && pk) print pk"|"psk"|"ep"|"aip"|"keep
      in_peer=0; pk=""; psk=""; ep=""; aip=""; keep=""
    }
    in_peer==1 {
      line=$0
      sub(/^[[:space:]]*/,"",line); sub(/[[:space:]]*$/,"",line)
      split(line, a, "=")
      key=a[1]; val=a[2]
      gsub(/[[:space:]]/, "", key); gsub(/^[[:space:]]+/, "", val); gsub(/[[:space:]]+$/, "", val)
      if (key=="PublicKey") pk=val
      else if (key=="PresharedKey") psk=val
      else if (key=="Endpoint") ep=val
      else if (key=="AllowedIPs") aip=val
      else if (key=="PersistentKeepalive") keep=val
    }
    END {
      if (in_peer && pk) print pk"|"psk"|"ep"|"aip"|"keep
    }
  ' "$CONF" | while IFS='|' read -r PEER_PK PEER_PSK PEER_EP PEER_AIP PEER_KEEP; do
    args="peer $PEER_PK"
    [ -n "$PEER_EP"   ] && args="$args endpoint $PEER_EP"
    [ -n "$PEER_AIP"  ] && args="$args allowed-ips $PEER_AIP"
    [ -n "$PEER_KEEP" ] && args="$args persistent-keepalive $PEER_KEEP"
    "$HACKS/bin/wg" set wg0 $args 2>>"$LOG"
    log "wg0 peer added: $PEER_PK"
  done
}
stop_wireguard() {
  "$HACKS/bin/ip" link del wg0 2>/dev/null
  # don't unload modules; cheap to leave loaded
  log "wg0 deleted"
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
# Append two INPUT rules idempotently. QCMAP's stock chain is policy DROP
# with an explicit `ACCEPT -i bridge0` for LAN; we add wg0 ingress and WG
# handshake. Under CGNAT the handshake rule is a no-op (carrier NATs the
# packet away before we see it) but it's correct if a future SIM/plan ever
# gives us a routable address.
ensure_firewall() {
  iptables -C INPUT -i wg0 -j ACCEPT 2>/dev/null \
    || iptables -A INPUT -i wg0 -j ACCEPT
  iptables -C INPUT -p udp --dport 51820 -j ACCEPT 2>/dev/null \
    || iptables -A INPUT -p udp --dport 51820 -j ACCEPT
  log "firewall: wg0 + udp/51820 INPUT rules asserted"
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
    stop_goahead
    start_dropbear
    start_orbix_api
    ensure_adblock_hosts; ensure_dnsmasq_hook
    start_idled
    start_schedule
    start_wireguard
    ensure_firewall
    ;;
  stop)    stop_schedule; stop_idled; stop_orbix_api; stop_dropbear; stop_wireguard; start_goahead ;;
  restart) $0 stop; sleep 1; $0 start ;;
  status)
    # svc-label  pidfile-stem  /proc/comm
    for row in \
      "dropbear   dropbear   dropbear"       \
      "idled      idled      orbic-idled"    \
      "orbix-api  orbix-api  orbix-api"      \
      "schedule   schedule   orbix-schedule" \
    ; do
      set -- $row; label=$1; stem=$2; comm=$3
      pidf="$HACKS/var/${stem}.pid"
      if is_alive "$pidf" "$comm"; then
        echo "$label: running (pid $(cat $pidf))"
      else
        echo "$label: stopped"
      fi
    done
    if grep -qF "$GOAHEAD_NOOP_MARKER" "$GOAHEAD_WRAPPER" 2>/dev/null; then
      echo "goahead: disabled (wrapper is noop)"
    elif pidof goahead >/dev/null 2>&1; then
      echo "goahead: running (pid $(pidof goahead))"
    else
      echo "goahead: stopped (wrapper unmodified)"
    fi
    if grep -qF "$MARKER" "$DNSMASQ_CONF" 2>/dev/null; then
      lines=$(grep -cvE '^(#|$)' "$ADBLOCK_HOSTS" 2>/dev/null)
      echo "adblock: hooked, ${lines:-0} active entries"
    else
      echo "adblock: not hooked"
    fi
    if lsmod 2>/dev/null | grep -q "^wireguard "; then
      peers=$("$HACKS/bin/wg" show wg0 peers 2>/dev/null | wc -l)
      echo "wireguard: loaded, $peers peer(s), interface $("$HACKS/bin/ip" -br addr show wg0 2>/dev/null | awk '{print $1" "$3}')"
    else
      echo "wireguard: not loaded"
    fi
    ;;
  adblock-reload) adblock_reload ;;
  wg-reload)      stop_wireguard; sleep 1; start_wireguard ;;
  *) echo "usage: $0 {start|stop|restart|status|adblock-reload|wg-reload}" >&2; exit 1 ;;
esac
