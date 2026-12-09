# Blog-worthy moments from the libipcs_msg capture

Raw notes while the details are fresh. Mine for a future post on
reverse-engineering the RC400L's admin IPC.

## The dead-end tour (which was the point)

The project's "kill goahead" phase went through three dead ends
before the shim worked, and each one taught something the shim's
final design assumed:

1. **Direct `libqcmap_client.so` bridge.** Cross-compiled a C++
   helper that linked against the device's own QCMAP class, with
   method signatures reverse-engineered from
   `nm -D | c++filt`. It built, loaded, segfaulted in
   `~QCMAP_Client()`, and when we quieted the dtor via `_exit()`,
   every method returned `rc=0 err=0` because `libqmi_cci`'s
   `qmi_client_get_service_list` found zero `QCMAP_MSGR`
   instances. Why: the service lives on a per-service UDS at
   `/data/qcmap_qmi_service_file` and libqmi_cci on this firmware
   has no transport registered to reach it. Three days of RE'd
   method signatures sitting unused in `src/qcmap_min.h`, kept
   in-tree for completeness.

2. **DGRAM MITM of `/tmp/MY_SOCKET`.** Moved the real socket aside,
   bound ours at the same path, forwarded both directions.
   Goahead died every time -- cpe_daemon's supervision kept
   respawning it, our MITM never saw bytes, and in the churn I
   managed to brick dropbear via some supervisor cascade more than
   once. Power cycles ensued.

3. **`qmi_fw.conf` theory.** Google says Qualcomm's QMI framework
   reads `/etc/qmi_fw.conf` to discover non-qmux transports. The
   file was stripped from the RC400L firmware. An agent found the
   canonical file in Sony Xperia and MSM8916 vendor rootdirs
   (three lines of debug-level env vars) -- dropping it in didn't
   unblock anything. The file is just logging config, not transport
   discovery, despite what the first wave of stackoverflow answers
   implies.

## The toolchain fight

GCC 14 on `nixpkgs` `pkgsCross.armv7l-hf-multiplatform` and a 2020
Yocto-era firmware disagree about almost everything:

- **Hard-float vs soft-float ABI.** The toolchain is hf, device is
  soft. Standalone binaries don't care (they do their own syscalls
  and never cross an ABI boundary), but LD_PRELOAD does, and
  `ld.so` refuses with "cannot be preloaded (internal error)" --
  that generic message cost about 40 minutes.
  - Fix: compile with `-mfloat-abi=softfp`, then `dd` byte 37 of
    the output ELF from `0x04` to `0x00` to clear the hard-float
    flag. GCC still writes the flag even in softfp mode.
  - Side problem: `gnu/stubs-hard.h` ships in the hf glibc
    headers, `gnu/stubs-soft.h` doesn't. Drop a zero-byte dummy
    stubs-soft.h in the include path and `softfp` compiles happily.

- **Modern glibc symbols.** The host's glibc 2.40 headers emit
  calls to `__isoc23_sscanf@GLIBC_2.38`, `fstat@GLIBC_2.33`,
  `dlsym@GLIBC_2.34`. Device glibc is 2.22. Any of these at
  load time means the binary won't start.
  - Fix: don't use the libc wrappers. Call `syscall(SYS_write)`
    etc. directly. The shim has zero libc dependencies beyond
    `__libc_start_main@GLIBC_2.4` (pinned with a `.symver` stanza
    + tiny shim-in-shim).

- **`dlsym` in libdl, Verneed in libc.** Modern glibc moved dlsym
  into libc. Old glibc has it in libdl. If the toolchain's libc
  has `dlsym@GLIBC_2.4` (it doesn't, but the linker is confused by
  the `.symver` hint) you get a Verneed record pointing at libc
  for a symbol the device only has in libdl. Load-time error:
  `symbol dlsym, version GLIBC_2.4 not defined in file libc.so.6`.
  - Fix: don't use `dlsym` at all. Override by name (that's what
    LD_PRELOAD does; the linker binds the hook to the hook's
    export by default) and call the real syscalls.

## The "not XML" twist

`libipcs_msg.so.0` exports
`ipcs_xmlNodeGetContent`, `ipcs_xmlAddChildNode`, `ipcs_check_body_valid`.
Every string suggested the IPC was XML. Three hours trying to
build an XML client. First byte over the wire: `0a 00 00 00`.
Second byte: `0x14`. Nothing with a `<` for 2kb.

It's a binary wire protocol -- the "xml" is dead code or a
different layer not used for this IPC. Classic "named function
keeps you from looking at the bytes" trap.

## The architecture

```
HTTP client (orbix-api / stock webui)
      ↓
goahead :80          (Embedthis GoAhead HTTP server, auth=basic)
      ↓  libipcs_msg over DGRAM Unix socket /tmp/MY_SOCKET
cpe_daemon (Verizon/Orbic-built dispatcher)
      ↓  libqcmap_client (C++ class QCMAP_Client)
QCMAP_ConnectionManager
      ↓  libqmi_cci over per-service UDS /data/qcmap_qmi_service_file
      ↓  (or qmuxd over /var/qmux_connect_socket for modem services)
QMI service (service_id=50 QCMAP_MSGR, or modem WDS/NAS/WMS)
      ↓  smd channel
modem firmware
```

Four layers of IPC wrapping one QMI call. Goahead's
retcode-109-unauthorized happens before the IPC even runs, which
is why "cellular/info" returned mostly zeros in our broken-auth
state -- AT path filled the fields it could, everything downstream
of `gaCall` silently defaulted.

## The pinnacle 8 bytes

First successful capture, the line that proved the whole thing:

    connect fd=20 n=14 2f746d702f4d595f534f434b4554 |/tmp/MY_SOCKET|
    read fd=20 n=8 0a00000000000000 |........|

The first 8 bytes we ever captured from cpe_daemon. We had just
spent 3 hours making a shared library load that in any sane
environment would have been `gcc -shared -fPIC`.

## Stack of lessons for the post

- "The library is named X" is a hypothesis, not a fact.
- LD_PRELOAD is the shortest path to ground truth on an embedded
  IPC when you can't `strace` and don't have the source.
- A 1-byte patchelf on the ELF header saved 2 days of fighting the
  toolchain.
- Every rename-socket-aside MITM attempt either works on the first
  try or costs a power cycle. Don't be clever.
- When goahead returns `retcode 109` and your wire-log is empty,
  the handler bailed on auth before touching the IPC. Fix auth
  first, trace second.
