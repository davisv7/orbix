# Kernel-module build for the RC400L

Target: `ORB400L_V1.2.0_BVZRT` -- MDM9607 ARMv7 Cortex-A7, Linux 3.18.48
built `Mon Aug 17 17:39:46 CST 2020`, vermagic
`3.18.48 preempt mod_unload ARMv7 p2v8`.

**What we ship:** `kmod/udp_tunnel.ko` (3.5 KB), `kmod/ip6_udp_tunnel.ko`
(3.3 KB), `kmod/wireguard.ko` (118 KB). Reproducible from
`scripts/build-kernel-modules.sh`.

## Why this is nontrivial

- Orbic / Franklin never published GPL kernel source for the RC400L firmware.
- Vanilla `kernel.org` Linux 3.18.48 + the device `.config` **doesn't produce
  a layout-compatible module**: struct `module` ends up with different
  fields than the device's running kernel, causing `kernel oops in
  module_refcount/m_show` on the first `lsmod` after insmod.
- The fix is to build against the **CodeLinaro msm-3.18 tree at the
  matching Qualcomm manifest tag** -- Qualcomm's downstream kernel has
  patches that change struct `module` even when the config matches.

## Tag selection

The device is Linux 3.18.48 built Aug 2020. CAF `msm-3.18` for MDM9x07
never shipped a 3.18.48 tag -- the branch jumps from the LE.BR.1.2.1
series (3.18.20) to LE.UM.2.3.6 (3.18.120). We use
**`LE.UM.2.3.6.c9-01200-9x07`** and force `Makefile:SUBLEVEL = 48` so
vermagic matches.

This works because for *out-of-tree modules* (no modversions, no symbol
CRCs), only vermagic and struct layout need to align. The CAF .120 tree
preserves the `struct module` layout the device's .48 kernel has,
because the TRACING / CPU_V7 / CPU_32v6K / PERF_EVENTS / etc. bits in
the device `.config` trigger the same conditional fields in both.

## Toolchain workarounds

Modern nix toolchain is gcc 14 / binutils 2.44; the 3.18 kernel build
needs a few host-side fixes:

- `KBUILD_HOSTCFLAGS="-fcommon"` -- kernel's `scripts/dtc/` has a
  `yylloc` multiple-definition error with modern linker defaults
  (`-fno-common`).
- `scripts/gcc-wrapper.py` uses Python 2 `print >>` syntax. Replace with a
  passthrough `os.execvp(sys.argv[1], sys.argv[1:])`.
- `scripts/setlocalversion` auto-appends `+` or `-g<sha>` to vermagic.
  Replace with `exit 0` (empty file + executable).
- `net/ipv4/Kconfig:NET_UDP_TUNNEL` is a silent `tristate` with no prompt.
  Patch in a prompt so `olddefconfig` keeps our `=m` choice.
- `KCFLAGS="-Dfallthrough="` -- wireguard-linux-compat's `compat/siphash`
  uses `fallthrough` as a statement keyword; 3.18 kernel's macro set
  predates it.

## Orchestrated by scripts/build-kernel-modules.sh

The script clones:
1. CodeLinaro `msm-3.18` at `LE.UM.2.3.6.c9-01200-9x07` (shallow, ~900 MB)
2. `wireguard-linux-compat` from upstream `zx2c4.com`

It runs under Nix: toolchain comes from `pkgsCross.armv7l-hf-multiplatform.buildPackages.gcc`.
Requires `kernel-work/kernel-config.full` to exist -- a `zcat /proc/config.gz`
from the running device.

## Install order on device

```sh
insmod /data/hacks/kmod/udp_tunnel.ko
insmod /data/hacks/kmod/ip6_udp_tunnel.ko
insmod /data/hacks/kmod/wireguard.ko
```

Then `ip link add dev wg0 type wireguard` + `wg setconf wg0 wg0.conf`.
All driven automatically by `init/hacks.sh start`.
