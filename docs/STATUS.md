# orbix status (2026-12-09)

## Services running on device

| Service | Port | Binary | Managed by |
|---|---|---|---|
| goahead (stock admin) | 80 | `/usr/bin/goahead` | stock init (survives until feature parity) |
| **orbix-api**         | 8080 | `/data/hacks/bin/orbix-api` | `/data/hacks/init/hacks.sh` |
| dropbear (SSH)        | 22 | `/data/hacks/bin/dropbear` | `/data/hacks/init/hacks.sh` |
| orbic-idled           | -  | `/data/hacks/bin/orbic-idled` | `/data/hacks/init/hacks.sh` |
| dnsmasq (DNS+DHCP)    | 53/67 | stock | QCMAP + our adblock conf include |

## URLs

- Stock Verizon admin:   `http://192.168.1.1/`
- **orbix (new)**:       `http://192.168.1.1:8080/`
- SSH:                   `ip netns exec rc400 ssh -i /root/.ssh/rc400l-proxy root@192.168.1.1`

## API surface

### Native (orbix-api does the work itself)

| Endpoint | What |
|---|---|
| GET /api/v1/health            | liveness, uptime, Go version |
| GET /api/v1/device/info       | model, FW string, kernel, serial |
| GET /api/v1/device/stats      | /proc uptime + loadavg + mem; battery from dmesg |
| GET /api/v1/wifi/ssids        | live /tmp/hostapd_wlan[0-3].conf (incl. latent guest APs) |
| GET+PUT /api/v1/adblock       | /data/hacks/etc/adblock-hosts + SIGHUP dnsmasq |
| GET+POST /api/v1/display      | /data/hacks/etc/display.json (screensaver cfg) |
| GET /api/v1/display/pixelart/<name> | raw RGB565 bytes |
| GET /api/v1/system/logs       | whitelist of log files + ?file= tail |
| GET+POST /api/v1/clients      | /proc/net/arp bridge0 + /data/hacks/etc/clients.json annots |
| GET+POST /api/v1/wifi/schedule | /data/hacks/etc/wifi-schedule.json (evaluator daemon TBD) |
| GET+POST+DELETE /api/v1/tokens | /data/hacks/etc/tokens.json (bearer tokens, auth not yet enforced) |
| GET /api/v1/config/backup     | JSON export of our own settings |
| POST /api/v1/config/restore   | JSON import |
| POST /api/v1/at/exec          | /dev/smd7 write+read (response capture imperfect) |

### Goahead-backed (orbix-api calls localhost:80 internally)

| Endpoint | Calls stock | Native? |
|---|---|---|
| GET /api/v1/cellular/info             | GetPinManageStatus + GetDialStatus + GetInternetMode + GetWirelessNetworkInfo | **yes (hybrid)** — AT for SIM/signal/operator/roaming; **ipcs-direct** for DialStatus, InternetMode, PinTimes, PukTimes, dataEnabled, dataRoamingAllowed. No goahead in the hot path; VoLTE and NetworkType remain 0 (not yet decoded) |
| POST /api/v1/cellular/data-roaming    | SetMobileDataRoamingStatus | **yes** — ipcs-direct (dstTask=4 msgId=0x9 + u32 allowed payload) |
| GET /api/v1/sms/inbox                 | GetSmsBoxInfo | **yes** — native AT+CMGL (text mode) |
| POST /api/v1/sms/send                 | SendSmsMessage | **yes** — native two-stage AT+CMGS |
| POST /api/v1/ussd/dial                | UssdOrigReq | **yes** — native AT+CUSD |
| POST /api/v1/system/reboot            | reboot | **yes** — exec /sbin/reboot |
| GET /api/v1/firewall                  | GetFirewallCfg | **yes** — reads /data/mobileap_firewall.xml |
| GET /api/v1/firewall/portforward      | GetPortFwdCfg (with fallback aliases) | **yes** — parses `iptables -t nat -S PREROUTING_PORTFORWARDING` |
| GET /api/v1/apn/profiles              | GetProfile | **yes** — ipcs-direct (dstTask=4 msgId=0 respLen=0xb48), extracts "Verizon" + APN strings from binary response |
| POST /api/v1/wifi/station/scan        | WifiStationScan | **yes** — ipcs-direct (dstTask=5 msgId=0x14), response is raw hex until fields are decoded |
| GET /api/v1/wifi/station/info         | GetWifiStationInfo | **yes** — ipcs-direct (dstTask=2 msgId=0x1791), raw hex |
| POST /api/v1/wifi/ssids/set           | SetWirelessInfo (securitykey re-encoded server-side) | no — SET path still needs the request-payload shape captured |
| GET /api/v1/wifi/ssids/full           | GetWirelessInfo + decrypt (RefreshPriKey + DecodePassword) | **partial** — ipcs-direct GetWirelessInfo (dstTask=5 msgId=0x64) returns SSIDs + plaintext keys inline; goahead fallback remains for the formatted JSON until response parser lands |
| POST /api/v1/admin/password           | ModifyPassword | no — update /etc/shadow or local creds file TODO |
| GET+POST /api/v1/privacy/carrier-mgmt | GetCWMPInfo + GetOmadmServerIp (+ Set) | no — config file port TODO |
| /api/v1/raw/{action|goform}/<name>    | generic passthrough to any of the 164 stock endpoints | n/a — escape hatch, keep |

## Frontend pages

Wired with real data: Home, Signal/Cellular, Wireless (read), Display +
screensaver, Connected clients, DNS adblock, Firewall, Port forwarding,
Wi-Fi client mode, APN profiles, SMS, USSD, AT console, Logs, Wi-Fi schedule,
Privacy, API tokens, Backup/restore, System admin.

Still placeholder:
WireGuard, Firmware upgrade, (full WiFi edit form).

## Hidden features surfaced

- USSD dialer ✓
- Wi-Fi client (station) mode ✓
- Full SMS write (send; delete + status reports TODO)
- Custom APN profiles (list; CRUD TODO)
- Manual cell-network selection: stock endpoint exists, UI TODO
- SIP accounts: stock endpoint exists, UI TODO
- SIM unlock submission: stock endpoint exists, UI TODO
- Privacy toggles (CWMP + OMA-DM): ✓
- WPS PIN control: stock endpoint exists, UI TODO
- Data roaming toggle: stock endpoint exists, UI TODO
- Admin username change: stock endpoint exists, UI TODO
- Config change audit log: stock endpoint exists, UI TODO

## What swap-out to :80 still needs

Before killing goahead:
- Remaining goahead-backed endpoints ported — see table above for the
  five or six still in the "no" column; all require QCMAP IPC with
  bigger struct arguments (qcmap_msgr_wlan_mode_enum_v01,
  qcmap_msgr_access_profile_v01, qcmap_msgr_station_mode_config_v01,
  qcmap_msgr_guest_profile_config_v01). Signatures are visible in
  nm | c++filt; struct layouts need to be RE'd from the binary (not
  recoverable from public sources -- see qcmap-bridge/README.md).
- Static assets moved off goahead's /var/www/
- Login / auth model in orbix-api (bearer tokens — done)
- OR: keep orbix-api on :8080 and just add an nginx-ish :80 shim that
  redirects to :8080. Decide when porting is closer to done.

## qcmap_bridge helper

Cross-compiled ARMv7 C++ binary at `/data/hacks/bin/qcmap_bridge`. Links
against the device's own `/usr/lib/libqcmap_client.so.1` (which hosts
the `QCMAP_Client` class) and talks to the running
`QCMAP_ConnectionManager` over QMI via qmuxd. Method signatures were
reconstructed from `nm -D | c++filt` on the stock binary; see
`qcmap-bridge/src/qcmap_min.h` for the hand-rolled header. Caveats:
- `~QCMAP_Client()` segfaults on this firmware (our reconstructed
  layout likely misses an internal field it tries to free); we call
  `_exit()` after each command instead of letting dtors run.
- Build pins `__libc_start_main` to GLIBC_2.4 via a .symver shim so
  the binary matches the device's glibc 2.22 ABI.
- Rerun `qcmap-bridge/bootstrap-sysroot.sh` after any firmware update.

## Known cosmetic issues

- Pixel art thumbs in Display page can't render as <img> until we add a
  server-side RGB565->PNG converter.
- AT console response capture is best-effort against /dev/smd7 reads.
  Switch to driving /usr/bin/atfwd_test for proper request/response.
- No auth on the orbix API yet; tokens page creates them but nothing
  is gated on their presence. Flip the middleware when the device
  LAN surface grows past our test environment.
