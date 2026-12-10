# orbix status (2026-12-09)

## Services running on device

| Service | Port | Binary | Managed by |
|---|---|---|---|
| goahead (stock admin) | 80 | `/usr/bin/goahead` (wrapper) | **disabled** by `hacks.sh stop_goahead`; wrapper swapped to no-op so cpe_daemon's respawn loop exits immediately. Backup at `$HACKS/var/goahead.wrapper.bak`. `hacks.sh stop` restores. |
| **orbix-api**         | 80 | `/data/hacks/bin/orbix-api` | `/data/hacks/init/hacks.sh` (takes :80 once goahead is disabled) |
| **orbix-schedule**    | -   | `/data/hacks/bin/orbix-schedule` | `/data/hacks/init/hacks.sh` (reads `/data/hacks/etc/wifi-schedule.json` on 1-min ticks; flips `wlan0` via `ip link`) |
| dropbear (SSH)        | 22 | `/data/hacks/bin/dropbear` | `/data/hacks/init/hacks.sh` |
| orbic-idled           | -  | `/data/hacks/bin/orbic-idled` | `/data/hacks/init/hacks.sh` |
| dnsmasq (DNS+DHCP)    | 53/67 | stock | QCMAP + our adblock conf include |

## URLs

- Stock Verizon admin:   gone — goahead disabled; orbix-api owns `:80` now
- **orbix (new)**:       `http://192.168.1.1/`
- SSH:                   `ip netns exec rc400 ssh -i /root/.ssh/rc400l-proxy root@192.168.1.1`

## Auth

`requireAuth` middleware is applied to the mux. Bootstrap mode (no tokens
yet) auto-passes so a fresh install can be configured. Once the first
token is minted, every non-`/health` request requires one of:

- `Authorization: Bearer <tok>`
- `X-Orbix-Token: <tok>`
- `?token=<tok>` (query param; logged)

Frontend stores the token in localStorage, flips to AuthBanner on any
401, and has a LOGOUT chip in the Topbar that POSTs `/api/v1/auth/logout`
and clears local storage.

## API surface

### Native file / proc / shell (orbix-api does the work itself)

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
| GET+POST /api/v1/wifi/schedule | /data/hacks/etc/wifi-schedule.json (orbix-schedule daemon enforces on 1-min ticks) |
| GET+POST+DELETE /api/v1/tokens | /data/hacks/etc/tokens.json |
| POST /api/v1/auth/logout      | revoke the bearer token used to make the request |
| GET /api/v1/config/backup     | JSON export of our own settings |
| POST /api/v1/config/restore   | JSON import |
| POST /api/v1/at/exec          | /dev/smd7 write+read (response capture imperfect) |
| POST /api/v1/admin/password   | rewrites the password hash on the manager user line in `/usrdata/data/usr/goahead/auth.txt` |
| POST /api/v1/admin/username   | rewrites the name=md5(user) field on the same line; caches plaintext at `/data/hacks/etc/admin-username` |
| GET+POST /api/v1/privacy/carrier-mgmt | reads/writes `/etc/xml/tr069/tr069.xml` + `/etc/xml/omadm/oma_dm_profile_list.xml` |
| GET+POST+DELETE /api/v1/wireguard/peers | wg-quick-style config at `/data/hacks/etc/wg/wg0.conf` + `wg set` via `/data/hacks/bin/wg` |
| GET /api/v1/wireguard/genkey  | shell out to `wg genkey` / `wg pubkey` |
| POST /api/v1/system/reboot    | exec /sbin/reboot |
| POST /api/v1/system/factory-reset | wraps QCMAP_CLI's Restore Factory Default (menu 1→7→y). Requires confirm="FACTORY_RESET" in body. |
| POST /api/v1/firmware/upload  | raw ZIP body → `/data/hacks/var/firmware-staged.zip` (max 128 MB) |
| GET+DELETE /api/v1/firmware   | metadata (bytes, sha256, ZIP-magic validity) / clear staged |
| POST /api/v1/firmware/flash   | copies staged → `/cache/update.zip`, writes `/cache/recovery/command`, reboots. Requires confirm="FLASH". |

### Ported off goahead (direct IPC to cpe_daemon or native AT)

| Endpoint | Stock equivalent | Native path |
|---|---|---|
| GET /api/v1/cellular/info             | GetPinManageStatus + GetDialStatus + GetInternetMode + GetWirelessNetworkInfo | **AT** for SIM/signal/operator/roaming; **ipcs-direct** for DialStatus, InternetMode, PinTimes, PukTimes, dataEnabled, dataRoamingAllowed. VoLTE + NetworkType u32s still return 0 — captures were taken while the device had no cellular registration. |
| POST /api/v1/cellular/data-roaming    | SetMobileDataRoamingStatus | **ipcs-direct** (dstTask=4 msgId=0x9 + u32 allowed payload) |
| GET+POST /api/v1/cellular/network-status / /network-scan / /network-register | GetNetworkList + ManualRegNetwork + SetNetworkSearchMode | **native AT+COPS** (COPS?, COPS=?, COPS=<mode>[,2,"MCCMNC"[,act]]) |
| GET+DELETE /api/v1/sms/inbox          | GetSmsBoxInfo + DelMessagesByType | **AT+CMGL "ALL"** (list) / **AT+CMGD=N or 0,delflag** (delete single/bulk) |
| POST /api/v1/sms/send                 | SendSmsMessage | **native two-stage AT+CMGS** (accepts `deliveryReport: bool` → AT+CSMP SRR bit) |
| POST /api/v1/sms/status-report        | SetSmsStatusReport | **AT+CNMI + AT+CSMP** (toggles SRR + where delivery reports land) |
| POST /api/v1/ussd/dial                | UssdOrigReq | **native AT+CUSD** |
| GET /api/v1/firewall                  | GetFirewallCfg | **reads /data/mobileap_firewall.xml** |
| GET /api/v1/firewall/portforward      | GetPortFwdCfg | **parses `iptables -t nat -S PREROUTING_PORTFORWARDING`** |
| GET+POST+PUT+DELETE /api/v1/apn/profiles | GetProfile + AddProfile + SetProfile + DeleteProfile | **ipcs-direct** (dstTask=4; Get=msgId=0, Set=1, Add=2, Delete=3). Payload layout documented in ipcs/client.go. |
| POST /api/v1/wifi/station/scan        | WifiStationScan | **ipcs-direct** (dstTask=5 msgId=0x14). Response now parses scanCount + the first SSID; entry stride for subsequent slots not yet pinned. |
| GET /api/v1/wifi/station/info         | GetWifiStationInfo | **ipcs-direct** (dstTask=2 msgId=0x1791). Returns connected=false when the payload is all-zero (unassociated); real-field offsets pending an associated capture. |
| GET /api/v1/wifi/station/connected-info | WifiStationConnectedInfo | **ipcs-direct** (dstTask=5 msgId=0x17) — raw hex + extracted strings |
| POST /api/v1/wifi/station/disconnect  | WifiStationDisconnect | **ipcs-direct** (dstTask=5 msgId=0x16) |
| POST /api/v1/wifi/ssids/set           | SetWirelessInfo | **ipcs-direct** (dstTask=5 msgId=0x66, 304-byte payload, asymmetric slot-0/slot-1 offsets — see da963c8) |
| GET /api/v1/wifi/ssids/full           | GetWirelessInfo + decrypt | **ipcs-direct** (dstTask=5 msgId=0x64) returns SSIDs + plaintext keys inline |
| GET /api/v1/wifi/wps                  | WifiWpsGet | **ipcs-direct** (dstTask=5 msgId=0x0f) — WPS enable flag |
| POST /api/v1/wifi/wps/pin             | WifiWpsGeneratePin + WifiWpsDefaultPin | **ipcs-direct** (dstTask=5 msgId=0x10/0x11) |
| GET /api/v1/sim/unlock-status         | GetSimlockStatus (probe side) | **ipcs-direct** (dstTask=3 msgId=0x62). Set-style unlock submission needs a locked-SIM capture. |

**Escape hatch:** `/api/v1/raw/{action|goform}/<name>` — generic passthrough to any of the 164 stock endpoints. Now **dead** since goahead is disabled; left in place if goahead is manually restored.

Each native handler above keeps a `gaCall` fallback for safety, but with goahead disabled those fallbacks will always fail. If a native path regresses, re-enable goahead via `hacks.sh stop; hacks.sh start_goahead` (restores the wrapper from backup).

## Frontend pages

Wired with real data: Home, Signal/Cellular, Wireless (read + edit),
Display + screensaver, Connected clients, DNS adblock, Firewall, Port
forwarding, Wi-Fi client mode (view), APN profiles (read), SMS (read +
send), USSD, AT console, Logs, Wi-Fi schedule, Privacy, API tokens,
Backup/restore, System admin, WireGuard admin. LOGOUT chip in Topbar.

Backend-only (UI still `Placeholder`):
- APN profile edit forms (POST/PUT/DELETE exist, UI shows list only)
- Manual network selection (scan/register)
- Admin username change
- SMS delete / status-report toggle
- WPS PIN view + generate/default
- SIM unlock status
- WiFi station Connect/Disconnect
- Firmware upgrade (upload/flash)

Unstarted:
- Bandwidth history sparkline on dashboard
- Signal history graph (1h RSSI/RSRP/SINR)
- Cell-tower band lock
- Config change audit log (`GetConfigLogs` wrapper)
- `WifiWpsSet` (actually configure WPS, beyond read/PIN rotate)
- 4 simultaneous SSIDs — hardware supports it, firmware configured for 2 but only `wlan0` has hostapd bound. Needs: figure out why QCMAP doesn't bring `wlan1` up (likely a conf condition or missing hostapd template), and whether the QCA driver caps VAPs per radio on this chipset. Driver + QCMAP dig, not an XML flag flip.
- SIP user-agent — Qualcomm reference stack has the admin surface (9 goahead actions + blank `/etc/xml/voice/voice_sip_cfg.xml`) but Verizon shipped no SIP stack. No `/dev/snd` on this puck, so baresip/pjsua would register but can't negotiate media. Paths: modem-VoLTE AT bridge (RTP pumping, weeks of work) OR add a USB audio dongle.
- Language preference (deprioritized)

## Hidden features surfaced

- USSD dialer ✓
- Wi-Fi client (station) mode — read + disconnect ✓; Connect needs valid-SSID capture
- Full SMS write (send + inbox + delete + status-report toggle) ✓
- Custom APN profiles — full CRUD ✓
- Manual cell-network selection — backend ✓
- Privacy toggles (CWMP + OMA-DM) ✓
- Data roaming toggle ✓
- WireGuard admin ✓
- WPS PIN read + rotate — backend ✓ (generate + default both surface the current PIN; actual rotation likely needs a follow-up WifiWpsSet)
- SIM unlock status — probe only; submission needs a locked-SIM capture
- Firmware upgrade (local image, flash via recovery command) ✓
- Admin username change ✓
- Factory reset (QCMAP_CLI wrapper) ✓
- Logout ✓
- SIP accounts — admin surface exists but no stack; real work is either a modem-VoLTE AT bridge or adding a USB audio dongle
- Config change audit log — endpoint exists on-device, not ported

## Remaining decode work

All three are blocked on new on-device captures, not on protocol work.

- `cellular/info` — `VolteStatus` + `NetworkDetailType` need a `GetWirelessNetworkInfo` capture while the device has active cellular registration. Current captures were all taken with the device deregistered (no live SIM).
- `WifiStationScan` — need a multi-AP capture (device in a crowded WiFi environment, station mode enabled) to pin per-entry stride + BSSID/security/channel/RSSI offsets. Current decoder only reliably returns the first SSID.
- `GetWifiStationInfo` — need a capture while the device is associated as a WiFi client. Current decoder returns `connected:false` when the response is all-zero (unassociated).

The LD_PRELOAD trace shim (`qcmap-bridge/src/ipcs_trace.c`) is now at
a 1024-byte capture window, enough for every endpoint we currently
know about. `scripts/capture-ipcs.sh` automates the restore-wrapper /
clear-log / drive-endpoints / re-disable flow.

## qcmap_bridge helper

Cross-compiled ARMv7 C++ binary at `/data/hacks/bin/qcmap_bridge`. **Dead
end — do not re-pursue.** Builds + loads but `qmi_client_get_service_list`
returns 0 for QCMAP_MSGR on this firmware. `backend/ipcs` (direct
`/tmp/MY_SOCKET` writes) supersedes this entire path and is what every
native handler uses today. Source retained in `qcmap-bridge/` as reference
for the LD_PRELOAD ipcs-trace shim, which was how the wire protocol was
reverse-engineered.

## Known cosmetic issues

- Pixel art thumbs in Display page can't render as `<img>` until we add
  a server-side RGB565→PNG converter.
- AT console response capture is best-effort against `/dev/smd7` reads.
  Switch to driving `/usr/bin/atfwd_test` for proper request/response.
- The APN GET response surfaces cpe_daemon's internal profile-slot ID
  at a slot offset previously thought to be `authmode`. DecodeProfileList
  now returns `authmode: 0` for every profile; the actual stored
  authmode isn't surfaced in GetProfile and would need RE'ing.
- DELETE `/api/v1/apn/profiles` takes cpe_daemon's internal profile ID
  as `index`, which is **not** the position in the GetProfile list.
  Callers may need to probe before relying on it.
