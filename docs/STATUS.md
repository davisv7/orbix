# orbix status (2026-12-09)

## Services running on device

| Service | Port | Binary | Managed by |
|---|---|---|---|
| goahead (stock admin) | 80 | `/usr/bin/goahead` (wrapper) | **disabled** by `hacks.sh stop_goahead`; wrapper swapped to no-op so cpe_daemon's respawn loop exits immediately. Backup at `$HACKS/var/goahead.wrapper.bak`. `hacks.sh stop` restores. |
| **orbix-api**         | 8080 | `/data/hacks/bin/orbix-api` | `/data/hacks/init/hacks.sh` |
| dropbear (SSH)        | 22 | `/data/hacks/bin/dropbear` | `/data/hacks/init/hacks.sh` |
| orbic-idled           | -  | `/data/hacks/bin/orbic-idled` | `/data/hacks/init/hacks.sh` |
| dnsmasq (DNS+DHCP)    | 53/67 | stock | QCMAP + our adblock conf include |

## URLs

- Stock Verizon admin:   `http://192.168.1.1/`  — **down** (goahead disabled)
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
| POST /api/v1/admin/password   | rewrites the user line in `/usrdata/data/usr/goahead/auth.txt` with md5(new) |
| GET+POST /api/v1/privacy/carrier-mgmt | reads/writes `/etc/xml/tr069/tr069.xml` + `/etc/xml/omadm/oma_dm_profile_list.xml` |
| GET+POST+DELETE /api/v1/wireguard/peers | wg-quick-style config at `/data/hacks/etc/wg/wg0.conf` + `wg set` via `/data/hacks/bin/wg` |
| GET /api/v1/wireguard/genkey  | shell out to `wg genkey` / `wg pubkey` |

### Ported off goahead (direct IPC to cpe_daemon or native AT)

| Endpoint | Stock equivalent | Native path |
|---|---|---|
| GET /api/v1/cellular/info             | GetPinManageStatus + GetDialStatus + GetInternetMode + GetWirelessNetworkInfo | **AT** for SIM/signal/operator/roaming; **ipcs-direct** for DialStatus, InternetMode, PinTimes, PukTimes, dataEnabled, dataRoamingAllowed. VoLTE + NetworkType u32s not yet decoded (return 0). |
| POST /api/v1/cellular/data-roaming    | SetMobileDataRoamingStatus | **ipcs-direct** (dstTask=4 msgId=0x9 + u32 allowed payload) |
| GET /api/v1/sms/inbox                 | GetSmsBoxInfo | **native AT+CMGL** (text mode) |
| POST /api/v1/sms/send                 | SendSmsMessage | **native two-stage AT+CMGS** |
| POST /api/v1/ussd/dial                | UssdOrigReq | **native AT+CUSD** |
| POST /api/v1/system/reboot            | reboot | **exec /sbin/reboot** |
| GET /api/v1/firewall                  | GetFirewallCfg | **reads /data/mobileap_firewall.xml** |
| GET /api/v1/firewall/portforward      | GetPortFwdCfg (with fallback aliases) | **parses `iptables -t nat -S PREROUTING_PORTFORWARDING`** |
| GET /api/v1/apn/profiles              | GetProfile | **ipcs-direct** (dstTask=4 msgId=0 respLen=0xb48), extracts "Verizon" + APN strings from binary response |
| POST /api/v1/wifi/station/scan        | WifiStationScan | **ipcs-direct** (dstTask=5 msgId=0x14), response is raw hex until fields are decoded |
| GET /api/v1/wifi/station/info         | GetWifiStationInfo | **ipcs-direct** (dstTask=2 msgId=0x1791), raw hex |
| POST /api/v1/wifi/ssids/set           | SetWirelessInfo (securitykey re-encoded server-side) | **ipcs-direct** (dstTask=5 msgId=0x66, 348-byte payload, asymmetric slot-0/slot-1 offsets — see da963c8) |
| GET /api/v1/wifi/ssids/full           | GetWirelessInfo + decrypt (RefreshPriKey + DecodePassword) | **ipcs-direct** GetWirelessInfo (dstTask=5 msgId=0x64) returns SSIDs + plaintext keys inline |

**Escape hatch:** `/api/v1/raw/{action|goform}/<name>` — generic passthrough to any of the 164 stock endpoints. Now **dead** since goahead is disabled; left in place as a nostalgia/debug shim if goahead is manually restored.

Each native handler above keeps a `gaCall` fallback for safety, but with goahead disabled those fallbacks will always fail. If a native path regresses, re-enable goahead via `hacks.sh stop; hacks.sh start_goahead` (restores the wrapper from backup).

## Frontend pages

Wired with real data: Home, Signal/Cellular, Wireless (read + edit), Display +
screensaver, Connected clients, DNS adblock, Firewall, Port forwarding,
Wi-Fi client mode, APN profiles, SMS, USSD, AT console, Logs, Wi-Fi schedule,
Privacy, API tokens, Backup/restore, System admin, WireGuard admin.

Still placeholder:
Firmware upgrade; full WiFi edit form may need a touch-up — the native
`SetWirelessInfo` (da963c8) hasn't been live-tested through the UI.

## Hidden features surfaced

- USSD dialer ✓
- Wi-Fi client (station) mode ✓
- Full SMS write (send; delete + status reports TODO)
- Custom APN profiles (list; CRUD TODO)
- Privacy toggles (CWMP + OMA-DM) ✓
- Data roaming toggle ✓
- WireGuard admin ✓
- Manual cell-network selection: stock endpoint exists, UI TODO
- SIP accounts: stock endpoint exists, deferred (no `/dev/snd` — media can't negotiate)
- SIM unlock submission: stock endpoint exists, UI TODO
- WPS PIN control: stock endpoint exists, UI TODO
- Admin username change: stock endpoint exists, UI TODO
- Config change audit log: stock endpoint exists, UI TODO
- Wi-Fi schedule enforcement daemon: config at `/data/hacks/etc/wifi-schedule.json`, no daemon reads it yet

## Remaining decode work

- `VoLTE` + `NetworkType` u32s in `cellular/info` — `GetWirelessNetworkInfo`
  already called, offsets just not wired into the decode path yet.
- `WifiStationInfo` / `WifiStationScan` — raw hex blobs; field offsets not
  pinned down.

## qcmap_bridge helper

Cross-compiled ARMv7 C++ binary at `/data/hacks/bin/qcmap_bridge`. **Dead end
— do not re-pursue.** Builds + loads but `qmi_client_get_service_list`
returns 0 for QCMAP_MSGR on this firmware. `backend/ipcs` (direct
`/tmp/MY_SOCKET` writes) supersedes this entire path and is what every
native handler uses today. Source retained in `qcmap-bridge/` as reference
for the LD_PRELOAD ipcs-trace shim, which was how the wire protocol was
reverse-engineered.

## Known cosmetic issues

- Pixel art thumbs in Display page can't render as <img> until we add a
  server-side RGB565->PNG converter.
- AT console response capture is best-effort against /dev/smd7 reads.
  Switch to driving /usr/bin/atfwd_test for proper request/response.
- No auth on the orbix API yet; tokens page creates them but nothing
  is gated on their presence. Flip the middleware when the device
  LAN surface grows past our test environment.
