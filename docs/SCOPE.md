# orbix scope

Working target: `ORB400L_V1.2.0_BVZRT` (Verizon Orbic Speed RC400L, MDM9207,
Linux 3.18 Yocto, 160 MB RAM, 128x128 ST7735S SPI LCD, 208 MB free on /data).

## Backend

- Keep QCMAP (the Qualcomm binary that talks QMI to the modem and drives
  hostapd / dnsmasq). Never reimplement SIM / LTE / SMS from scratch -- too
  much risk and hidden state.
- **Replace `goahead` + `password_encode` bespoke crypto** with a small Go
  HTTP daemon (`orbix-api`) that:
  - serves static UI files
  - exposes clean REST at `/api/v1/` (JSON, OpenAPI'd)
  - uses signed-cookie or JWT auth, not XOR-permutation
  - either proxies to the existing `/action/*` endpoints during migration or
    talks directly to QCMAP's dbus/IPC and the on-device config XMLs
- Over time, the goahead process is removed from the image entirely.

## Frontend

- **Aesthetic:** old-school Linksys (ca. 2002). Cornflower/navy header, pale
  blue bg, white content panes, Tahoma/Verdana, chunky beveled buttons, blue
  underlined links, hairline gray borders. Tables with 1px gray gridlines.
- **Tech:** Preact + HTM (no build step). Vanilla CSS with custom properties
  for theming. Keep the full bundle under ~50 KB gzipped.
- Reuse the live `/api/v1/` endpoints; no backend-for-frontend layer.

## Feature set (committed)

### Core / feature parity with stock UI
- Home dashboard: signal/battery/WAN/clients overview
- WiFi settings: all 4 SSIDs (primary 2.4G, primary 5G, Guest AP 2, Guest AP 3)
- SMS: threaded view, inbox + send
- Firewall / port forwarding / DMZ
- DHCP + DNS
- Device info / statistics / system log
- System admin / reboot / factory reset
- Firmware upgrade

### New features committed
- **Display settings page**: screensaver toggle, pixel-art gallery (upload,
  reorder, enable/disable), cycle time, QR behavior ("all enabled SSIDs" / "primary only").
- **DNS adblock editor**: hosts file management from the browser, SIGHUP
  dnsmasq on apply.
- **Bandwidth history graph** on dashboard (sparkline + larger view page).
- **Named connected clients**: label, note, block toggle.
- **Scheduled Wi-Fi**: on/off by hour / day-of-week.
- **Cell tower info + band lock**: current cell, signal history, force LTE bands.
- **Backup / restore config**: downloadable JSON. Restore is importable --
  one file = clone settings to a second RC400L.
- **Signal history graph**: 1-hour RSSI / RSRP / SINR.
- **WireGuard client**: remote-reach the device without port-forwarding
  acrobatics.
- **AT command console**: gated behind an "advanced mode" toggle.
- **API tokens**: for scripted access; replace per-call admin password.
- **Config as code**: the restore-JSON becomes a device inventory format.

### Dropped / deferred
- Bootloader-stage startup animation (lives in `aboot` partition; EDL required
  to touch; risk/reward isn't there yet).
- Prometheus metrics endpoint.
- Syslog forwarding.
- Webhook on events.
- Full QCMAP replacement.

## Build and iterate

- Daily loop: `make`, push binaries + `/var/www/web/` tree via
  rsync-over-SSH (dropbear), test on the live device.
- Flashable firmware image is the final packaging step, not a prerequisite
  for iteration.
