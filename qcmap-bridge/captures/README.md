# Captured libipcs_msg traces

LD_PRELOAD traces from a running goahead talking to cpe_daemon over
`/tmp/MY_SOCKET`. Captured with `src/ipcs_trace.c` built via
`../build-shim.sh`.

## Wire protocol

Each HTTP `/action/*` or `/goform/*` call on goahead opens a FRESH
Unix DGRAM socket to `/tmp/MY_SOCKET`, exchanges bytes, and closes.

Per-request handshake:

```
cpe_daemon → client:  8 bytes  0a 00 00 00 00 00 00 00
    (hello / channel ready)
client → cpe_daemon:  8 bytes  14 00 00 00 <u32 body_len>
    (request header; type 0x14 = REQUEST)
client → cpe_daemon:  <body_len> bytes
    (request body; begins with u32 src_task_id, u32 dst_task_id,
     u32 msg_id, 0xffffffff, 16 zero bytes, then type/size,
     then variable payload including URL path and params)
cpe_daemon → client:  8 bytes  64 25 f7 b6 <u32 body_len>
    (response header; magic 0xb6f72564 + response size)
cpe_daemon → client:  <body_len> bytes
    (response body; includes the JSON-like ASCII strings goahead
     later renders as the HTTP response body)
```

## Captures

- `first-capture.txt` — initial trace of `/api/v1/apn/profiles` and
  a stray `/action/GetProfile`. Shows the handshake and three nested
  action calls over the same connection lifecycle.
- `multi-endpoint.txt` — longer trace covering
  `/api/v1/cellular/info`, `/api/v1/wifi/ssids/full`, and
  `/api/v1/apn/profiles`. Enough variety to RE the msg_id -> action
  mapping.

## Reading a capture

Each line looks like `<direction> fd=<N> n=<bytes> <hex> |<ascii>|`.
The 44-byte and 108-byte request bodies share a common prefix layout
(see field notes in ipcs_trace.c). URLs appear as ASCII inside the
body for the longer variant.
