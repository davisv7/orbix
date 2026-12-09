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
| GET /api/v1/cellular/info             | GetPinManageStatus + GetDialStatus + GetInternetMode + GetWirelessNetworkInfo | **partial** — AT+CPIN/CSQ/COPS/CREG cover SIM, signal, operator, roaming; goahead fills DialStatus, InternetMode, VoLTE, NetworkType, PIN/PUK try counts |
| GET /api/v1/sms/inbox                 | GetSmsBoxInfo | **yes** — native AT+CMGL (text mode) |
| POST /api/v1/sms/send                 | SendSmsMessage | **yes** — native two-stage AT+CMGS |
| POST /api/v1/ussd/dial                | UssdOrigReq | **yes** — native AT+CUSD |
| POST /api/v1/system/reboot            | reboot | **yes** — exec /sbin/reboot |
| GET /api/v1/firewall                  | GetFirewallCfg | **yes** — reads /data/mobileap_firewall.xml |
| GET /api/v1/firewall/portforward      | GetPortFwdCfg (with fallback aliases) | **yes** — parses `iptables -t nat -S PREROUTING_PORTFORWARDING` |
| GET /api/v1/apn/profiles              | GetProfile | partial — XML read path TODO |
| POST /api/v1/wifi/station/scan        | WifiStationScan | no — needs QCMAP WiFi driver access (no wpa_cli on device) |
| GET /api/v1/wifi/station/info         | GetWifiStationInfo | no — same |
| POST /api/v1/wifi/ssids/set           | SetWirelessInfo (securitykey re-encoded server-side) | no — QCMAP owns the persistent state; raw hostapd writes get clobbered |
| GET /api/v1/wifi/ssids/full           | GetWirelessInfo + decrypt (RefreshPriKey + DecodePassword) | no — same |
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
- All goahead-backed endpoints ported to native (QCMAP_CLI driver or XML reads)
- Static assets moved off goahead's /var/www/
- Login / auth model in orbix-api (bearer tokens + maybe cookie flow)
- OR: keep orbix-api on :8080 and just add an nginx-ish :80 shim that
  redirects to :8080. Decide when porting is closer to done.

## Known cosmetic issues

- Pixel art thumbs in Display page can't render as <img> until we add a
  server-side RGB565->PNG converter.
- AT console response capture is best-effort against /dev/smd7 reads.
  Switch to driving /usr/bin/atfwd_test for proper request/response.
- No auth on the orbix API yet; tokens page creates them but nothing
  is gated on their presence. Flip the middleware when the device
  LAN surface grows past our test environment.
