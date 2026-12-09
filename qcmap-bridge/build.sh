#!/bin/sh
# Build qcmap_bridge -- the small ARMv7 helper that lets orbix-api
# talk to QCMAP_ConnectionManager through the device's own
# libqcmap_client.so without going through goahead HTTP.
#
# Requires a sysroot at $(pwd)/sysroot populated with the device's
# /lib and /usr/lib libraries. Run bootstrap-sysroot.sh once per
# device firmware to refresh those.
set -eu
cd "$(dirname "$0")"

CXX=/nix/store/ap7j43f656220sdh2l8a982139alqlai-armv7l-unknown-linux-gnueabihf-gcc-wrapper-14.3.0/bin/armv7l-unknown-linux-gnueabihf-g++
CC=/nix/store/ap7j43f656220sdh2l8a982139alqlai-armv7l-unknown-linux-gnueabihf-gcc-wrapper-14.3.0/bin/armv7l-unknown-linux-gnueabihf-gcc
SYS="$(pwd)/sysroot"

mkdir -p build

# Shim keeps __libc_start_main pinned to GLIBC_2.4 so the output binary
# runs on the device's 2.22 libc instead of the host toolchain's
# modern glibc.
"$CC" -c -O2 --sysroot="$SYS" src/libcstart_shim.c -o build/libcstart_shim.o

"$CXX" -std=c++11 -O2 \
	--sysroot="$SYS" \
	-Wl,--dynamic-linker=/lib/ld-linux.so.3 \
	-Wl,-rpath=/usr/lib:/lib \
	-Wl,--no-copy-dt-needed-entries \
	-Wl,--unresolved-symbols=ignore-in-shared-libs \
	-Wl,--wrap=__libc_start_main \
	-L"$SYS/usr/lib" -L"$SYS/lib" \
	-I src \
	src/qcmap_bridge.cpp build/libcstart_shim.o \
	-lqcmap_client -lqmi_cci -lqmi_client_qmux \
	-o build/qcmap_bridge

echo "built: $(ls -la build/qcmap_bridge | awk '{print $5, $NF}')"
