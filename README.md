# orbix

Self-hosted admin for the Verizon Orbic Speed RC400L (`ORB400L_V1.2.0_BVZRT`).
Replaces the stock `goahead` web admin with a native Go HTTP daemon
and exposes the features Verizon's firmware had buried.

**Background:**
- [the most underpriced overpriced router](https://htlc.dev/posts/wireguard-in-kernel-on-a-hotspot-without-source/) — WireGuard in the kernel on a hotspot without published source
- [the hundred and twenty-nine hidden endpoints](https://htlc.dev/posts/throwing-out-the-vendor-admin/) — reverse-engineering the IPC and replacing the whole admin

## What you get

A single Go binary (`orbix-api`) serving a Preact admin UI on port 80
in place of the stock `goahead`.

**In-kernel WireGuard.** The release tarball ships `wireguard.ko`,
`udp_tunnel.ko`, and `ip6_udp_tunnel.ko` cross-built for the device's
Linux 3.18.48 kernel from the CAF msm-3.18 source tree. The admin UI
manages peers via `wg` + `ip` (also shipped); `hacks.sh start_wireguard`
loads the modules on boot. Costs ~50 KB resident vs ~15 MB for the
userspace alternatives, which on a 97 MB-usable device is real.

**35 stock endpoints ported** off `goahead` via a mix of direct IPC
to `cpe_daemon` (`/tmp/MY_SOCKET`), native AT commands on `/dev/smd7`,
and direct XML / config-file reads.

**14 features Verizon's UI never exposed:** USSD dialer, Wi-Fi station
mode (use someone else's Wi-Fi as the WAN uplink), APN profile CRUD,
manual cell-network selection, WPS PIN control, SIM unlock status,
firmware upgrade, WireGuard admin, SMS CRUD (send + inbox + delete +
delivery-report toggle), data roaming toggle, privacy toggles (CWMP +
OMA-DM), admin username change, factory reset, logout.

Also:

- Bearer-token auth with bootstrap mode (first install = anonymous
  until a token is minted)
- `orbix-schedule` companion daemon that enforces a Wi-Fi schedule
  JSON on 1-minute ticks
- DNS adblock with dnsmasq SIGHUP integration
- Connected clients view with persistent annotations
- Config backup / restore (one-shot clone a settings file to another
  puck)

The `goahead` stock admin is disabled at boot by swapping its wrapper
to a no-op, freeing port 80 (which `orbix-api` then takes over) and a
few megabytes of resident memory. Nothing in `orbix-api` depends on it
once installed.

Full endpoint matrix and what's still partial / unstarted:
[`docs/STATUS.md`](docs/STATUS.md).

## Install

Fast path, from a release tarball:

```sh
# On your host (with ssh access to the device):
curl -L https://github.com/davisv7/orbix/releases/latest/download/orbix-v0.1.0.tar.gz -o /tmp/orbix.tar.gz
scp /tmp/orbix.tar.gz root@192.168.1.1:/tmp/
ssh root@192.168.1.1 'cd /data/hacks && tar xzf /tmp/orbix.tar.gz --strip-components=1 && ./init/hacks.sh start'
```

Then open `http://192.168.1.1/`. On a fresh install you'll land
in bootstrap mode — `POST /api/v1/tokens` to mint your first bearer
token, paste it into the UI, done.

Prerequisite: the device needs to be rooted and have `/data/hacks/`
provisioned (bin/, var/, etc/, init/, web/). See
[`docs/LEARNINGS.md`](docs/LEARNINGS.md) for device-access details.

## Build from source

Needs the Go 1.22+ toolchain:

```sh
cd backend
CGO_ENABLED=0 GOARCH=arm GOARM=7 GOOS=linux go build -o orbix-api .

cd ../schedule-daemon
CGO_ENABLED=0 GOARCH=arm GOARM=7 GOOS=linux go build -o orbix-schedule .
```

Rebuilding `ipcs_trace.so` (dev-only LD_PRELOAD shim for
reverse-engineering new endpoints) has three distinct toolchain
gotchas — see [`docs/LEARNINGS.md`](docs/LEARNINGS.md). The default
release tarball ships a pre-built copy at
`qcmap-bridge/prebuilt/ipcs_trace.so`.

GitHub Actions cross-builds + attaches a release tarball on every
`v*` tag push via [`.github/workflows/release.yml`](.github/workflows/release.yml).

## Repository layout

| path | what |
|---|---|
| `backend/`           | `orbix-api`: Go HTTP server; one file per feature; `ipcs/` is the direct-to-cpe_daemon IPC client |
| `frontend/`          | Preact + HTM admin UI, no build step, Cisco-Linksys-ca.-2004 aesthetic |
| `schedule-daemon/`   | `orbix-schedule`: evaluates `wifi-schedule.json` on 1-min ticks |
| `qcmap-bridge/`      | LD_PRELOAD trace shim + its captures (the source of truth for every native IPC call); the `qcmap_bridge` CGO path here is a documented dead end |
| `init/hacks.sh`      | SysV init hook that starts/stops the whole stack |
| `scripts/`           | On-device capture helper + build scripts |
| `kernel-work/`       | Kernel + out-of-tree module builds (WireGuard etc.) |
| `kmod/`              | Pre-built kernel modules shipped to `/data/hacks/kmod/` |
| `pixelart/`          | RGB565 image generator for the LCD screensaver |
| `screens/`           | C source for the fb0 daemon (QR + screensaver) |
| `host/`              | Host-side helpers (file push, SSH) |
| `docs/`              | STATUS (what's shipped), SCOPE (why), LEARNINGS (how/gotchas) |

## Docs

- [`docs/STATUS.md`](docs/STATUS.md) — authoritative state-of-shipped; backlog with capture-blocked and design-blocked items called out
- [`docs/SCOPE.md`](docs/SCOPE.md) — design intent, aesthetic, scoping rationale (164 vs 35)
- [`docs/LEARNINGS.md`](docs/LEARNINGS.md) — operational knowledge: device access, cross-compile walls, dead ends, RE references, the capture→port workflow

## Non-goals

- Modifying the modem firmware (never touch that — Verizon SIM
  activation is tied to it)
- Replacing QCMAP (Qualcomm's device-management binary — it stays and
  does the heavy lifting; `orbix-api` is a thin shim that calls into
  cpe_daemon's IPC)

## License

[MIT](LICENSE).
