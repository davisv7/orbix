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

## Current status: links but fails service discovery

The binary builds, loads libqcmap_client, and constructs `QCMAP_Client`
successfully. Method calls return failure (rc=0, err=0) because
`qmi_client_get_service_list` finds **zero** instances of QCMAP_MSGR
on this firmware.

Root cause: `/etc/qmi_fw.conf` is stripped. libqmi_cci reads that file
to know which transport plugins to use beyond the default `qmux`.
Without it, libqmi_cci only looks on the modem's qmux socket for
services. QCMAP_MSGR is a *local* QMI service — `QCMAP_ConnectionManager`
registers via libqmi_csi and publishes on the UDS socket
`/data/qcmap_qmi_service_file`, which libqmi_cci has no way to find.

Goahead itself sidesteps this: it doesn't use libqcmap_client, it uses
libqcmapipc (which only exports the IDL; the actual IPC machinery is
inlined into the goahead binary and talks to that UDS directly).

## Where to go next (ordered by effort)

Bottom line from investigation: **this firmware's goahead doesn't use
libqcmap_client at all.** It talks to a separate `cpe_daemon` process
over a custom XML-over-DGRAM IPC at `/tmp/MY_SOCKET`, via
`libipcs_msg.so.0`. `cpe_daemon` holds the one healthy QCMAP_Client
instance. So the remaining goahead-backed endpoints can be killed by
either:

1. **`libipcs_msg` subprocess helper.** Mirror the pattern of
   qcmap_bridge but link against `libipcs_msg.so.0` and call
   `ipcs_send_request_sync`. Needs: (a) RE'ing the 8-arg C signature
   from goahead's call site (see `objdump -d` around `0x256bc`);
   (b) learning the XML envelope format for each endpoint (snoop with
   MITM below). Time: likely 2-3 hours per endpoint for the first
   one, ~30 minutes per endpoint after the pattern is established.

2. **DGRAM MITM at `/tmp/MY_SOCKET`.** Infrastructure is already
   in-tree -- see `src/mitm_run2.sh` style setup in dev notes. The
   capture gotcha is that goahead holds a persistent fd to the real
   socket from boot, so you have to rename the real socket aside and
   restart goahead for MITM to see traffic. One restart gives you
   bytes for every `/action/*` that touches cpe_daemon; from there,
   match bytes to endpoints.

3. **IPC-router / QRTR transport for libqcmap_client.** The direct
   bridge (this project) is currently blocked on `libqmi_cci` service
   discovery returning 0 instances. Adding `/etc/qmi_fw.conf` with the
   canonical 3-line Qualcomm debug config (included in the repo now)
   didn't unblock it; the real issue is probably that QCMAP_MSGR
   isn't published on qmux at all -- it lives only on the per-service
   UDS at `/data/qcmap_qmi_service_file`, which libqmi_cci on this
   firmware has no registered transport to reach. Lowest ROI of the
   three.

## Known signatures (for future lift)

Tested; segfault on firmware is in the dtor only (ctor + call work
mechanically, but the QMI layer underneath returns no service):

- `GetRoaming(uint8_t*, qmi_error_type_v01*)` -> int (1 ok, 0 fail)
- `SetRoaming(uint8_t,  qmi_error_type_v01*)` -> int
- `GetFirewall(uint8_t*, uint8_t*, qmi_error_type_v01*)` -> int
- `GetWWANStatus(uint32_t*, uint32_t*, qmi_error_type_v01*)` -> int
- `GetIPv4State(uint8_t*, qmi_error_type_v01*)` -> int
- `GetWebserverWWANAccess(uint8_t*, qmi_error_type_v01*)` -> int
- `GetWWANPolicy(void* [120 bytes], qmi_error_type_v01*)` -> int.
  Response struct is 120 bytes at offset +16 of a 136-byte QMI
  response buffer; copied in via memcpy only if the optional-TLV
  presence byte at offset +8 is 1. Request is zero bytes (QMI msg_id
  0x50).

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

---

## Follow-up (2026-12-09)

**Captured the actual wire protocol.** See `captures/` for hex+ascii
dumps of goahead<->cpe_daemon traffic for three `/api/v1/*` endpoints.

Key findings:

- The IPC is **binary, not XML**. The strings in `libipcs_msg.so`
  (`ipcs_xmlAddChildNode`, etc.) are a leftover from a different
  Qualcomm reference design -- the actual encoding is a custom
  fixed-header + variable-body framing.
- Request/response share an **8-byte header**: `[u32 type][u32 len]`.
  Server hello is `type=0x0a`, client request is `type=0x14`,
  server response starts with magic `0xb6f72564` (little-endian).
- Request body starts with `[u32 src_task_id][u32 dst_task_id]
  [u32 msg_id][0xffffffff][16 zero bytes]`. The URL (`/action/...`)
  appears as ASCII inside the body for actions with path args.
- Response body contains the JSON-ish response data as ASCII mixed
  with binary length fields.

Next step: write a minimal Go client that opens
`/tmp/MY_SOCKET` as a UDS, emits the right request bytes per
endpoint, and parses the response. That replaces every remaining
goahead-backed endpoint in one pass.

## Build + deploy of the LD_PRELOAD shim

```sh
./build-shim.sh                        # builds build/ipcs_trace.so
# install wrapper that forces LD_PRELOAD on every goahead respawn
ssh root@device '
    cp /usr/bin/goahead /usr/bin/goahead.real &&
    cat > /usr/bin/goahead <<EOF
#!/bin/sh
exec env LD_PRELOAD=/data/hacks/bin/ipcs_trace.so /usr/bin/goahead.real "$@"
EOF
    chmod +x /usr/bin/goahead
'
# push the shim
scp build/ipcs_trace.so root@device:/data/hacks/bin/
# kill goahead; cpe_daemon respawns through the wrapper with shim loaded
ssh root@device 'killall goahead; sleep 2; pidof goahead.real'
# trigger any orbix-api endpoint that goes through goahead; watch:
ssh root@device 'cat /tmp/ipcs_trace.log'
```

## Soft-float cross-compile notes

The nixpkgs cross toolchain is `armv7l-unknown-linux-gnueabihf`
(hard-float). The RC400L firmware is soft-float. LD_PRELOAD refuses
to load a hard-float `.so` into a soft-float process ("cannot be
preloaded"). Workaround baked into `build-shim.sh`:

1. Compile with `-mfloat-abi=softfp`.
2. Provide a dummy `gnu/stubs-soft.h` (nix glibc headers only ship
   `stubs-hard.h`).
3. After link, patch byte 37 of the ELF header `0x04` -> `0x00` to
   clear the hard-float flag. GCC still emits it with softfp.
4. Avoid any libc fn newer than GLIBC_2.4 (device has glibc 2.22).
   The shim uses `syscall(SYS_...)` directly for sendto/read/write
   etc., so there's no dlsym involvement at all.
