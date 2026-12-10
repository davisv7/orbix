# orbix learnings

Operational and RE knowledge accumulated across the build. Living
reference; add to it as surprises land. State of what's shipped lives
in `STATUS.md`; this is "here's what will bite you."

---

## Device access

The RC400L is behind a Linux netns `rc400` on the host — plugging the
puck in by default would otherwise hijack the host's default route
via DHCP.

**SSH:**
```
ip netns exec rc400 ssh -i /root/.ssh/rc400l-proxy \
    -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
    root@192.168.1.1
```

**curl from host (works even if dropbear is down, as long as the
network stack is alive):**
```
ip netns exec rc400 curl -s http://192.168.1.1/api/v1/health                  # orbix-api
# (goahead is disabled on-device — if you need it back, `hacks.sh stop` restores it on :80)
```

**After a USB disconnect / power cycle,** the USB-net interface
re-enumerates in the root namespace as `ens27u8` and needs to be
moved back into the netns:
```
ip link set ens27u8 netns rc400
ip netns exec rc400 ip link set ens27u8 up
ip netns exec rc400 ip addr add 192.168.1.2/24 dev ens27u8
ip netns exec rc400 ip route add default via 192.168.1.1
```

**Credentials:**
- Goahead admin: `admin` / `laundryday` (md5s in `auth.txt` on-device
  at `/usrdata/data/usr/goahead/auth.txt`; plaintext cached at
  `/data/hacks/etc/admin-password`). `auth.txt` is reboot-persistent;
  never do a global `sed` rewrite over it — edit only the manager
  user line.
- orbix-api is bearer-token-authed; tokens live at
  `/data/hacks/etc/tokens.json`. Delete that file to drop orbix-api
  into bootstrap mode, where the first `POST /api/v1/tokens` is
  anonymous.

**Processes that matter on-device:**
- `goahead` (stock web admin — now disabled at boot by `hacks.sh`)
- `cpe_daemon` (QCMAP gateway — the server side of `/tmp/MY_SOCKET`)
- `QCMAP_ConnectionManager` (the thing that actually drives hostapd /
  dnsmasq / modem)
- `orbix-api`, `dropbear`, `orbic-idled`, `orbix-schedule`

---

## Power-cycle recovery

Expect to wedge the device occasionally. When it happens, **ask for
a power cycle** — the puck is on a user's desk and they're faster
than any in-band recovery attempt.

In-band attempts that have failed in the past:
- Manually relaunching `goahead` with guessed args
- Killing `cpe_daemon` to break out of a respawn loop
- `hacks.sh stop` from an SSH shell (it stops dropbear, you lock
  yourself out)

If `dropbear` is dead but orbix-api + goahead are still reachable on
8080 / 80, try `/api/v1/system/reboot` first — sometimes a soft
reboot brings everything back without needing the physical unplug.

If network reachability is gone entirely, it's a power cycle. After
the puck comes back, you'll need the netns re-enumeration recipe
above.

---

## Cross-compile toolchain (ARMv7 for glibc-2.22)

**Toolchain:** nix cross-gcc 14.3, prefix
`armv7l-unknown-linux-gnueabihf-`. Note: `gnueabihf` = hard-float ABI,
but the device is soft-float.

Standalone binaries (orbix-api, orbix-schedule) are easy — `CGO_ENABLED=0
GOARCH=arm GOARM=7 GOOS=linux go build` just works, Go emits its own
syscalls.

**LD_PRELOAD shims** are where it gets painful. Three walls, in order:

1. **ABI mismatch (hard-float toolchain, soft-float device).**
   ELF flags `0x5000400` (hf) vs `0x5000000` (soft). ld.so refuses
   LD_PRELOAD across the boundary with the opaque message
   `"cannot be preloaded (internal error): ignored"`. Fix:
   - Compile with `-mfloat-abi=softfp`
   - `dd` byte 37 of the output ELF header from `0x04` to `0x00` to
     clear the hard-float flag the compiler still emits even in softfp
     mode. See `qcmap-bridge/build-shim.sh`.
   - softfp needs a dummy `gnu/stubs-soft.h` because the hf glibc
     headers only ship `stubs-hard.h`. A zero-byte file in the include
     path is enough.

2. **Modern glibc symbol versions.** Host gcc emits refs to
   `__isoc23_sscanf@GLIBC_2.38`, `fstat@GLIBC_2.33`,
   `dlsym@GLIBC_2.34` (modern glibc moved dlsym into libc). Device
   has GLIBC_2.4 at best. Fix: **don't use libc wrappers at all in a
   shim.** Call `syscall(SYS_write)`, `syscall(SYS_open)`, etc.
   directly. `__libc_start_main` is the single stubborn ref — pin it
   via a `.symver` shim object linked in alongside the main source.

3. **`dlsym` Verneed binding.** Even with `.symver dlsym,dlsym@GLIBC_2.4`
   the linker assigns the Verneed record to `libc.so.6` because the
   host toolchain has `dlsym@GLIBC_2.4` there. On device,
   `dlsym@GLIBC_2.4` only lives in `libdl.so.2`, so the dynamic linker
   fails with `symbol dlsym, version GLIBC_2.4 not defined in file
   libc.so.6`. Don't fight this — don't use `dlsym` at all. In
   `ipcs_trace.c` the shim overrides libc functions **by name** (which
   LD_PRELOAD does for free) and calls `syscall()` to reach the real
   kernel path. No resolution step needed.

**Sysroot:** `qcmap-bridge/sysroot/` holds a copy of the device's
`/lib` + `/usr/lib` — needed for linking against `libqcmap_client.so`
and the specific glibc the device ships. Refresh with
`qcmap-bridge/bootstrap-sysroot.sh` after a firmware update.

**RPATH noise:** `patchelf --remove-rpath` after build strips the
`/nix/store/...` paths the nix wrapper embeds. Harmless but makes the
output 300 bytes larger and `ldd` confusing.

Each wall costs ~40 minutes of "cannot be preloaded" debugging if you
forget. The pattern in `qcmap-bridge/build-shim.sh` is the straight
line — copy it when starting any new shim.

---

## Dead ends (do not re-explore)

Three paths each looked promising for 30+ minutes before failing;
some have leftover code in the repo that invites re-exploration.

**1. Direct `libqcmap_client.so` CGO bridge.** The `qcmap-bridge/`
directory has a working-ish C++ helper that links against the device's
own `QCMAP_Client` class (method signatures RE'd via `nm -D | c++filt`).
It builds, loads, and every call returns `rc=0 err=0`. Root cause:
`qmi_client_get_service_list` returns **zero** instances of
`QCMAP_MSGR` because the service publishes on
`/data/qcmap_qmi_service_file` and `libqmi_cci` has no transport
registered to reach it on this firmware. `backend/ipcs` bypasses this
entirely by speaking directly to `cpe_daemon` over `/tmp/MY_SOCKET`.
Keep the source as scaffolding (`qcmap_min.h` is a useful method
reference), but **do not re-wire a handler path to it.**

**2. `/etc/qmi_fw.conf` theory.** Stackoverflow + agent first-pass
searches suggest this file is the transport-plugin manifest. It is
not. The canonical file is a 3-line debug-level override
(`QMI_CCI_DEBUG_LEVEL=5`, `QMI_CSI_DEBUG_LEVEL=5`). Dropping in
anything else changes nothing about service discovery. Real transport
registration happens somewhere else in libqmi_cci we never pinned
down, and we didn't need to.

**3. MITM at `/tmp/MY_SOCKET` by renaming the socket aside.**
Technically works, but goahead holds a persistent fd to the real
socket from boot, so you have to kill goahead and let cpe_daemon's
supervision respawn it to see any traffic. Fiddly, and several runs
cascaded into dropbear crashing. The LD_PRELOAD shim path
(`qcmap-bridge/src/ipcs_trace.c`) is strictly better — it attaches
to the running goahead and captures bytes without touching socket
topology.

---

## Reverse-engineering references for MDM9607 siblings

Qualcomm's `QCMAP_Client.h` is NDA-walled; six+ vendor-blob mirrors,
CodeLinaro, Yocto layers, Quectel SDKs — none ship it. Clean-room
from the on-device binary is the path. These public RE references
for sibling devices are useful cross-checks:

**JioFi JMR1140** (same MDM9607 + QCMAP, different carrier skin):
- https://github.com/GauravM512/jioFi-4-JMR1140 — symbol audits of
  `libqcmap_client.so`, firmware dumps
- https://github.com/mehtashubham958/JIO_FI-JMR1140-Reverse-Engineering
  — struct layouts, readelf analysis

**Quectel EC25** (same chipset):
- https://github.com/EliotCao/ql-ol-sdk — Quectel's QuecOpen SDK;
  mostly their `ql_*.h` facades, handy for parameter-name hints.

**Chinese write-ups with partial struct signatures:**
- https://blog.csdn.net/suiyuan19840208/article/details/103463921 —
  `qcmap_cm_wlan_conf_t`, `qcmap_msgr_wlan_mode_enum_v01`,
  `Set/GetWLANConfig`
- https://blog.csdn.net/alimingh/article/details/90720753 —
  `ConnectBackHaul`
- https://www.cnblogs.com/huangguanyuan/p/17927863.html
- https://www.cnblogs.com/ricks/p/9968888.html —
  `qcmap_msgr_wwan_call_type_v01`

**Diff reference:** Osmocom hosts an EC25 firmware blob useful for
symbol-table diffing: https://osmocom.org/attachments/download/4221/ec25-firmware.tar.bz2

---

## New-endpoint RE workflow

The repeatable path for turning a goahead `/action/<Name>` into a
native `backend/ipcs` call:

1. **Make sure goahead is up.** `hacks.sh stop; hacks.sh start_goahead`
   restores the LD_PRELOAD wrapper from its backup; goahead respawns
   under the trace shim.
2. **Clear the log:** `: > /tmp/ipcs_trace.log` on-device.
3. **Drive the endpoint.** Either through the stock UI in a browser
   (most reliable), or via a small Go CLI that uses the project's
   `backend/goahead` client to log in + POST. Browser is easier when
   the endpoint needs a full input form (e.g., Add/SetProfile).
4. **Pull the log** and parse writes. The task-header shape (44 bytes
   at the start of each write) tells you `dstTask`, `msgId`, and
   whether the call is Get (payload=0) or Set (has payload).
5. **Decode the payload bytes** against the JSON that goahead's
   response layer produced — the field offsets map one-to-one in
   almost every case.
6. **Port:** add a `Request` constructor in `backend/ipcs/client.go`,
   a `Decode*` helper in `backend/ipcs/decode.go` if the response is
   structured, and a handler in `backend/*.go`.
7. **Re-disable goahead** via `hacks.sh start` so the device goes back
   to its post-commit state.

`scripts/capture-ipcs.sh` automates steps 1–4 for the common case.

**Set-style requests that goahead rejects pre-IPC** (retcode 101 /
103) won't produce a captured payload. The usual cause is
validation that needs real state (an actual SIM, an associated WiFi
station, a valid APN format). Port the Get-side shape and leave a
TODO for the Set-side until the test state is available.

---

## Known cosmetic / behavioral gotchas

- **cpe_daemon response magic varies.** The response frame's upper
  and lower bytes are constant (`0x64` at [0], `0xb6` at [3]); the
  middle two bytes seem to track per-connection state. `ipcs.Call`
  accepts both observed values (`0xb6f72564` from goahead's view in
  LD_PRELOAD captures, `0xb6f09564` from orbix-api's direct calls)
  and soft-validates on the sentinel bytes for anything else.
- **APN DELETE index semantics.** The `index` field in
  `DELETE /api/v1/apn/profiles` is cpe_daemon's internal slot ID,
  NOT the position in the `GetProfile` response list.
- **GetProfile +140 is not authmode.** `DecodeProfileList` zeros it;
  cpe_daemon writes a monotonically-increasing slot ID at that offset
  for every Add.
- **WifiWps Generate/Default PIN both return the current PIN** on this
  firmware — actual rotation probably needs a follow-up `WifiWpsSet`.
