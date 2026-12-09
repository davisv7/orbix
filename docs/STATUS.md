# orbix status (2026-12-09)

## What runs on the device

| Service | Port | Binary | Managed by |
|---|---|---|---|
| goahead (stock admin) | 80 | `/usr/bin/goahead` | stock init, untouched |
| **orbix-api**         | 8080 | `/data/hacks/bin/orbix-api` | `/data/hacks/init/hacks.sh` |
| dropbear (SSH)        | 22 | `/data/hacks/bin/dropbear` | `/data/hacks/init/hacks.sh` |
| orbic-idled           | -  | `/data/hacks/bin/orbic-idled` | `/data/hacks/init/hacks.sh` |
| dnsmasq (DNS+DHCP)    | 53/67 | stock | QCMAP, we appended an adblock `addn-hosts=` line to `/data/dnsmasq.conf` |

`orbix-api` is the new backend. `goahead` is still on :80 until the frontend
reaches feature parity. The device auto-launches all four via the SysV init
symlink `/etc/rc5.d/S99hacks -> /data/hacks/init/hacks.sh`.

## URLs

- Stock Verizon admin (unchanged):  http://192.168.1.1/
- **orbix** (new, under development): http://192.168.1.1:8080/
- SSH:                                `ip netns exec rc400 ssh -i /root/.ssh/rc400l-proxy root@192.168.1.1`

## What works end-to-end in orbix

- **Home dashboard** — live uptime, load avg, memory, battery (level/voltage/temp
  parsed from kernel `odm_notify` dmesg lines), device info, SSID overview.
- **Wireless page** — view-only list of the 4 SSID slots sourced from the live
  `/tmp/hostapd_wlan[0-3].conf` files QCMAP generates at AP-up.
- **DNS adblock editor** — full CRUD on `/data/hacks/etc/adblock-hosts` with
  automatic `SIGHUP` to dnsmasq on apply.
- **Backup / restore** — download/upload `orbix-backup.json v1`. Currently
  covers adblock; shape is forward-compatible for the rest.
- 5-second poll for live chip updates in the topbar.

## What's placeholders

- Display settings (screensaver toggle, pixel-art picker, cycle time, QR behavior)
- Full WiFi edit (SSID/password/security/broadcast/etc. per slot)
- Firewall / port fwd / DMZ
- SMS (threaded view)
- Scheduled Wi-Fi (on/off by time)
- Signal / cell tower / band lock + signal history
- Named connected clients
- WireGuard client
- AT command console
- API tokens
- Logs + firmware upgrade

## Known issues

- Status chips show `--` until the first `/api/v1/health` + `/api/v1/device/stats`
  completes; replace with a skeleton later.
- The home-page "Memory" string fuses "used" and "total" with pre-formatted
  bytes; could be a stacked bar.
- `orbix-api` runs as root (the device has no multi-user setup). Fine for now;
  move to a dedicated user when we drop cap bits we don't need.

## Recovery

- **Lost SSH** (dropbear died or we killed it)? Port-24 nc listener is usually
  still alive. Run `printf 'echo ALIVE\nexit\n' | ip netns exec rc400 nc -w 3 192.168.1.1 24`.
  If dead, re-exploit with `rc400l/Orbic-Rayhunter/scripts/orbic-open-shell.py`.
- **Bricked flash**? Nothing has been flashed. The 5/5 filesystem backup under
  `rc400l/Orbic-Rayhunter/backups/20261209-V1.2.0/` is the restore point.
- **OTA push**? Blocked -- `/usr/bin/{oma_dm,dmclient,mdm-daemon}` are renamed
  to `.orx-disabled` (reversible via the undo manifest in backups/).

## Screenshots

`docs/screenshots/`:
- `after-orbix-home.png`     — live dashboard with real stats
- `after-orbix-wifi.png`     — SSID overview page
- `after-orbix-adblock.png`  — DNS adblock editor (with demo entries)
- `after-orbix-backup.png`   — backup / restore page
- `before-stock-login.png`   — Verizon stock login page
- `before-stock-home.png`    — Verizon stock home (unauth, blank -- JS gated)

Authenticated stock screenshots (for a fair before/after): take them in a
real browser when you're on the device WiFi. The chromium headless + cookie
injection needs WebSocket CDP, which isn't cheap to set up on this box.

## Build and deploy

```sh
make            # cross-compiles everything (C binaries + Go api)
make deploy     # pushes to the device, restarts hacks.sh services
make pixelart   # regenerates the demo RGB565 pixel art
```

## Scope reminder

See `docs/SCOPE.md`. Linksys-era aesthetic is locked. All medium-value
features are IN; Prometheus / syslog / webhook are deferred.
