# orbix scope

The "why" doc. State-of-shipped lives in `STATUS.md`.

## Target

`ORB400L_V1.2.0_BVZRT` -- Verizon Orbic Speed RC400L. MDM9207,
Linux 3.18 Yocto, 160 MB RAM, 128x128 ST7735S SPI LCD, 208 MB free
on /data.

## Backend design

- **Keep QCMAP.** Qualcomm's binary handles QMI to the modem, drives
  hostapd + dnsmasq, and owns the actual network stack. Never
  reimplement SIM / LTE / SMS from scratch.
- **Replace `goahead` + `password_encode` bespoke crypto** with a small
  Go HTTP daemon (`orbix-api`) that:
  - serves static UI files
  - exposes clean REST at `/api/v1/` (JSON)
  - uses bearer tokens, not XOR-permutation
  - talks to QCMAP via on-device IPC: direct writes to
    `/tmp/MY_SOCKET` where available, native AT commands for modem
    operations, direct XML / config-file reads elsewhere
- goahead is retired once orbix-api covers every endpoint the UI uses.
  No proxy fallback -- parity first, then flip.

## Frontend

- **Aesthetic:** old-school Linksys (ca. 2002). Navy/cornflower header,
  pale blue bg, white content panes, Tahoma, chunky beveled buttons,
  blue underlined links, hairline gray borders. Tables with 1px gray
  gridlines.
- **Tech:** Preact + HTM (no build step). Vanilla CSS with custom
  properties for theming. Keep the full bundle under ~50 KB gzipped.
- Reuse the live `/api/v1/` endpoints; no backend-for-frontend layer.

## Scoping rationale

goahead has 164 endpoints compiled in. The stock UI only uses 35 of
them. The other 129 include cool features Verizon buried. We port the
35 for parity and surface the hidden features we actually want.

## Dropped / deferred

- Bootloader-stage startup animation (needs EDL + aboot flashing)
- Prometheus metrics endpoint
- Syslog forwarding
- Webhook on events
- Full QCMAP replacement
- CWMP / OMA-DM beyond "disable" toggle

## Build and iterate

- Daily loop: `make`, push binaries + `/data/hacks/web/` tree via
  rsync-over-SSH (dropbear), test on the live device.
- Flashable firmware image is the final packaging step, not a
  prerequisite for iteration.
