# qcmap-bridge

Thin ARMv7 C++ helper that lets `orbix-api` call into the device's own
`libqcmap_client.so` (which hosts the `QCMAP_Client` class) to replace
goahead-backed admin endpoints with direct QCMAP IPC.

## How it works

- The bridge is a single-use CLI: `qcmap_bridge <subcommand> [args]`
  → emits one line of JSON on stdout and exits.
- It constructs a `QCMAP_Client`, invokes the method named by the
  subcommand, prints the result as JSON, and calls `_exit()` to
  deliberately skip the destructor (which segfaults on our firmware,
  probably because the reconstructed class layout is missing an
  internal field).
- `orbix-api` forks the bridge per call via `qcmapCall` in
  `backend/qcmap.go`. A package-level mutex serializes calls because
  the underlying QMI client can't tolerate overlapping requests.

## Why a C++ subprocess and not CGO

The Qualcomm `QCMAP_Client.h` header is proprietary and not publicly
available — I hunted through CodeLinaro, Android vendor blob mirrors,
and Yocto layers; none ship it. Method signatures are recovered by
running `nm -D libqcmap_client.so.1.0.0 | c++filt` on the device's
binary; see [src/qcmap_min.h](src/qcmap_min.h) for the hand-rolled
subset header.

A standalone subprocess keeps the RE'd signatures firewalled from the
Go server — if we get a struct layout wrong, only the bridge
segfaults, not `orbix-api`.

## Build

Requires a sysroot of the device's own libraries (its glibc 2.22 and
libstdc++ 3.4.20 are older than any nixpkgs cross-toolchain default):

    ./bootstrap-sysroot.sh   # one-time, over the netns proxy ssh
    ./build.sh                # builds build/qcmap_bridge

Then use the orbix Makefile's `deploy` target to push the binary to
`/data/hacks/bin/qcmap_bridge` on the device.

## Adding a new method

1. Find the symbol: `nm -D sysroot/usr/lib/libqcmap_client.so.1.0.0 | c++filt | grep <Method>`
2. Add the declaration to `src/qcmap_min.h`. Named types in the
   mangled signature (`P18qmi_error_type_v01`, etc.) must be declared
   as `enum` or `struct` with the exact 18/31/... character name,
   never typedef'd to a primitive, or g++ will mangle the wrong type.
3. Add a subcommand to `src/qcmap_bridge.cpp` that calls the method
   and emits JSON.
4. Add a Go wrapper in `backend/qcmap.go`.
5. `make deploy` and test.

## Known-working methods

- `GetRoaming` / `SetRoaming`
- `GetFirewall`
- `GetWWANStatus`
- `GetIPv4State`
- `GetWebserverWWANAccess`

## Methods still to do

Each of these requires reconstructing one or more `qcmap_msgr_*_v01`
structs. Public RE references exist for the same chip family at
`github.com/mehtashubham958/JIO_FI-JMR1140-Reverse-Engineering` and
`github.com/GauravM512/jioFi-4-JMR1140`.

- `GetWLANConfig` / `SetWLANConfig` — kills the password_encode dance
  for the wifi SSID edit form.
- `GetWWANPolicy` / `SetWWANPolicy` — current APN config.
- `GetStaticNatConfig` / `AddStaticNatEntry` / `DeleteStaticNatEntry` —
  port forwarding CRUD (today we only read via iptables).
