#!/bin/sh
# Build ipcs_trace.so -- the LD_PRELOAD shim that logs libipcs_msg
# traffic between goahead and cpe_daemon.
#
# Key toolchain workarounds for the RC400L:
#   * Device is soft-float (flags 0x5000000). Nix cross toolchain is
#     hard-float. Compile with -mfloat-abi=softfp, then flip byte 37
#     of the ELF header 0x04 -> 0x00 to clear the hard-float flag.
#   * Device glibc is 2.22; avoid any libc fns newer than GLIBC_2.4.
#     We use direct syscall() for everything so dependency resolution
#     is trivial.
#   * Device dlsym lives in libdl, host toolchain binds Verneed to
#     libc -- so we don't use dlsym at all. Overrides work by just
#     having the same name as the libc symbol.
set -eu
cd "$(dirname "$0")"
CC=/nix/store/ap7j43f656220sdh2l8a982139alqlai-armv7l-unknown-linux-gnueabihf-gcc-wrapper-14.3.0/bin/armv7l-unknown-linux-gnueabihf-gcc
SYS="$(pwd)/sysroot"
mkdir -p build
"$CC" -shared -fPIC -O2 --sysroot="$SYS" -mfloat-abi=softfp \
    -I src \
    -Wl,--no-warn-mismatch \
    -Wl,--no-copy-dt-needed-entries \
    -Wl,--unresolved-symbols=ignore-in-shared-libs \
    src/ipcs_trace.c -o build/ipcs_trace.so
# Clear the hard-float flag bit in the ELF header
printf '\x00' | dd of=build/ipcs_trace.so bs=1 seek=37 count=1 conv=notrunc 2>/dev/null
# Strip embedded /nix/store rpath
/nix/store/5mrhn7sj5hmx1sqqj1568sya450yarvx-patchelf-0.15.2/bin/patchelf --remove-rpath build/ipcs_trace.so
ls -la build/ipcs_trace.so
