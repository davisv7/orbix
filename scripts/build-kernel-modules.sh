#!/usr/bin/env bash
# Rebuild udp_tunnel.ko + ip6_udp_tunnel.ko + wireguard.ko for the Orbic RC400L
# (ORB400L_V1.2.0_BVZRT, MDM9607, Linux 3.18.48).
# Outputs land in ./kmod/.
#
# Prereqs: Nix with pkgsCross.armv7l-hf-multiplatform available.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$ROOT/kernel-work
mkdir -p "$WORK"

# 1. Toolchain + python2 shim
CROSS_BIN=$(nix-build '<nixpkgs>' -A pkgsCross.armv7l-hf-multiplatform.buildPackages.gcc --no-out-link)/bin
mkdir -p "$WORK/py2shim"
cat > "$WORK/py2shim/python2" <<'PY'
#!/usr/bin/env bash
exec python3 "$@"
PY
chmod +x "$WORK/py2shim/python2"

export ARCH=arm
export CROSS_COMPILE=armv7l-unknown-linux-gnueabihf-
export PATH="$CROSS_BIN:$WORK/py2shim:$PATH"
HFLAGS="-fcommon -Wno-error"

# 2. CAF kernel source at the matching Qualcomm manifest tag.
# CAF never shipped a 3.18.48 tag (they jumped .20 -> .120). We take .120
# and force SUBLEVEL=48 for vermagic match -- struct module layout aligns
# because all the TRACING / CPU bits match (which vanilla kernel.org doesn't
# have).
cd "$WORK"
if [ ! -d caf-msm-3.18 ]; then
  git clone --depth 1 --branch LE.UM.2.3.6.c9-01200-9x07 \
    https://git.codelinaro.org/clo/la/kernel/msm-3.18.git caf-msm-3.18
fi
cd caf-msm-3.18

# 3. Patch the build environment for modern toolchains + exact vermagic.
# device vermagic: 3.18.48 preempt mod_unload ARMv7 p2v8
sed -i 's|^SUBLEVEL = 120$|SUBLEVEL = 48|' Makefile
# kill setlocalversion so no "+" suffix on vermagic
: > scripts/setlocalversion
chmod +x scripts/setlocalversion
# python3-ify the gcc wrapper (checks for forbidden warnings via python2 syntax)
cat > scripts/gcc-wrapper.py <<'PY'
#!/usr/bin/env python3
import os, sys
os.execvp(sys.argv[1], sys.argv[1:])
PY
chmod +x scripts/gcc-wrapper.py
# add prompts so olddefconfig doesn't eat our choices
sed -i '/^config NET_UDP_TUNNEL$/{n;s|tristate|tristate "orbix: force"|;}' net/ipv4/Kconfig

# 4. Device config (pull /proc/config.gz zcat'd from the live device).
[ -s "$ROOT/kernel-work/kernel-config.full" ] || {
  echo "missing $ROOT/kernel-work/kernel-config.full (zcat /proc/config.gz on device)" >&2
  exit 1
}
cp "$ROOT/kernel-work/kernel-config.full" .config
# enable the UDP tunnel modules
if grep -q '^# CONFIG_NET_UDP_TUNNEL is not set' .config; then
  sed -i 's|^# CONFIG_NET_UDP_TUNNEL is not set$|CONFIG_NET_UDP_TUNNEL=m|' .config
fi
# drop CONFIG_LOCALVERSION_AUTO (adds git SHA to vermagic)
sed -i 's|^CONFIG_LOCALVERSION_AUTO=y$|# CONFIG_LOCALVERSION_AUTO is not set|' .config

# 5. Prepare + build the UDP tunnel modules
rm -rf include/config include/generated
yes '' | make KBUILD_HOSTCFLAGS="$HFLAGS" HOSTCFLAGS="$HFLAGS" olddefconfig
make -j"$(nproc)" KBUILD_HOSTCFLAGS="$HFLAGS" HOSTCFLAGS="$HFLAGS" modules_prepare
make -j"$(nproc)" KBUILD_HOSTCFLAGS="$HFLAGS" HOSTCFLAGS="$HFLAGS" \
  KCFLAGS="-Wno-error -Dfallthrough=" \
  net/ipv4/udp_tunnel.ko net/ipv6/ip6_udp_tunnel.ko

# 6. wireguard-linux-compat (upstream out-of-tree WireGuard for pre-5.6 kernels)
cd "$WORK"
if [ ! -d wireguard-linux-compat ]; then
  git clone --depth 1 https://git.zx2c4.com/wireguard-linux-compat
fi
# Nuke the udp_tunnel compat shim since we now have the real symbols
sed -i '/ccflags-y += -I\$(kbuild-dir)\/compat\/udp_tunnel\/include/d' wireguard-linux-compat/src/compat/Kbuild.include
sed -i '/wireguard-y += compat\/udp_tunnel\/udp_tunnel.o/d' wireguard-linux-compat/src/compat/Kbuild.include
cd wireguard-linux-compat/src
make KERNELDIR="$WORK/caf-msm-3.18" clean
make KERNELDIR="$WORK/caf-msm-3.18" \
  KBUILD_HOSTCFLAGS="$HFLAGS" HOSTCFLAGS="$HFLAGS" \
  KCFLAGS="-Wno-error -Dfallthrough=" module

# 7. Strip everything + stash in $ROOT/kmod/
STRIP="$CROSS_BIN/armv7l-unknown-linux-gnueabihf-strip"
OBJC="$CROSS_BIN/armv7l-unknown-linux-gnueabihf-objcopy"
mkdir -p "$ROOT/kmod"
for KO in \
  "$WORK/caf-msm-3.18/net/ipv4/udp_tunnel.ko" \
  "$WORK/caf-msm-3.18/net/ipv6/ip6_udp_tunnel.ko" \
  "$WORK/wireguard-linux-compat/src/wireguard.ko"
do
  BASE=$(basename "$KO")
  "$STRIP" --strip-debug "$KO"
  "$OBJC" --remove-section=.ARM.extab* --remove-section=.ARM.exidx* \
    --remove-section=.note.gnu.build-id "$KO" "$ROOT/kmod/$BASE"
done

echo
echo "built:"
ls -la "$ROOT/kmod/"
