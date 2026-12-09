# orbix

Custom firmware mods for the Verizon Orbic Speed RC400L (`ORB400L_V1.2.0_BVZRT`).

**Scope:** retro-utility admin UI, 128x128 LCD daemon (QR + screensaver), reboot-persistent SSH,
DNS ad-blocking capability, WPA2-AES default, secure-by-default factory image.

## Layout

| path | what |
|---|---|
| `client/` | Python admin-API client (`rc_api.py`) and one-shot config scripts |
| `screens/` | C source for the fb0 daemon (QR + pixel art + spiral) and the idle watcher |
| `pixelart/` | Procedural RGB565 generator + stock assets |
| `init/` | SysV init hook (`hacks.sh`) installed as `/etc/rc5.d/S99hacks` |
| `host/` | Host-side helpers (file push, open shell, etc.) |
| `docs/` | Current-state notes |

## Build

```sh
make           # cross-compile all ARMv7 static binaries into build/
make pixelart  # regenerate the demo pixel art RGB565 files
```

The host must have Nix with a usable `pkgsCross.armv7l-hf-multiplatform.pkgsStatic` toolchain.

## Device install (iterative)

Open a root shell on the device first (`scripts/orbic-open-shell.py` from
`doublegate/Orbic-Rayhunter`), then push binaries into `/data/hacks/bin/` via SSH or
`host/push-file.sh`. Reboot-persistence is via `/etc/rc5.d/S99hacks` -> `/data/hacks/init/hacks.sh`.

## Firmware image

Not yet. Once the per-feature tooling is stable we bundle `/data/hacks` into the rootfs
of a flashable image. The stock "Local Update" admin endpoint is the first-choice flash path;
Qualcomm EDL (`05c6:9008`) is the recovery net.

## Non-goals

- Modifying the modem firmware (NEVER touch that; Verizon SIM activation is tied to it)
- Replacing QCMAP (Qualcomm's device-management binary; it stays)

