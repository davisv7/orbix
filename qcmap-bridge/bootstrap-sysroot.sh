#!/bin/sh
# One-time (per firmware) sysroot bootstrap: pull every library the
# bridge needs off the device via ssh. The host nix toolchain's
# modern glibc / libstdc++ are incompatible with the device's
# 2.22 / GLIBCXX_3.4.20; the only way to get a buildable link is to
# point the linker at the device's own .so files.
set -eu
cd "$(dirname "$0")"

SSH="ip netns exec rc400 ssh -i /root/.ssh/rc400l-proxy -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null root@192.168.1.1"

mkdir -p sysroot/lib sysroot/usr/lib

LIB_FILES="libc.so.6 ld-linux.so.3 libpthread.so.0 librt.so.1 libm.so.6 libdl.so.2 libgcc_s.so.1"
USR_FILES="libqcmap_client.so.1.0.0 libqcmap_cm.so.1.0.0 libqmi_cci.so.1.0.0 libqmi_client_qmux.so.1.0.0 libqmi_encdec.so.1.0.0 libqmiidl.so.1 libqmiservices.so.1.0.0 libxml.so.0 libconfigdb.so.0 libdsutils.so.1 libdiag.so.1 libtime_genoff.so.1 libqcmapipc.so.1 libglib-2.0.so.0 libgthread-2.0.so.0 libstdc++.so.6.0.20"

for f in $LIB_FILES; do
	$SSH "cat /lib/$f" > sysroot/lib/$f
done
for f in $USR_FILES; do
	$SSH "cat /usr/lib/$f" > sysroot/usr/lib/$f
done

# Create versionless symlinks the linker looks for (-lqcmap_client -> libqcmap_client.so).
cd sysroot/usr/lib
for f in *.so.1.0.0; do
	ln -sf "$f" "${f%.0.0}"
done
ln -sf libstdc++.so.6.0.20 libstdc++.so.6
ln -sf libstdc++.so.6      libstdc++.so
for base in libqcmap_client libqcmap_cm libqmi_cci libqmi_client_qmux libqmi_encdec libqmiservices libxml libconfigdb libdsutils libdiag libtime_genoff libqcmapipc libglib-2.0 libgthread-2.0; do
	# find first matching libN.so.* and link libN.so -> that
	for cand in "$base".so.*; do
		[ -e "$cand" ] && ln -sf "$cand" "$base.so" && break
	done
done
echo "sysroot ready."
