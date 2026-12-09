# orbix scope

Working target: `ORB400L_V1.2.0_BVZRT` (Verizon Orbic Speed RC400L, MDM9207,
Linux 3.18 Yocto, 160 MB RAM, 128x128 ST7735S SPI LCD, 208 MB free on /data).

## Backend

- Keep QCMAP (the Qualcomm binary that talks QMI to the modem and drives
  hostapd / dnsmasq). Never reimplement SIM / LTE / SMS from scratch.
- **Replace `goahead` + `password_encode` bespoke crypto** with a small Go
  HTTP daemon (`orbix-api`) that:
  - serves static UI files
  - exposes clean REST at `/api/v1/` (JSON, OpenAPI'd)
  - uses signed-cookie or JWT auth, not XOR-permutation
  - talks to QCMAP via on-device IPC: parse the XML configs directly, drive
    QCMAP_CLI with piped stdin for the modem-side operations, signal
    dnsmasq / hostapd on changes
- `goahead` is retired once orbix-api covers every endpoint the UI uses.
  No proxy fallback -- parity first, then flip.

## Frontend

- **Aesthetic:** old-school Linksys (ca. 2002). Navy/cornflower header,
  pale blue bg, white content panes, Tahoma, chunky beveled buttons, blue
  underlined links, hairline gray borders. Tables with 1px gray gridlines.
- **Tech:** Preact + HTM (no build step). Vanilla CSS with custom
  properties for theming. Keep the full bundle under ~50 KB gzipped.
- Reuse the live `/api/v1/` endpoints; no backend-for-frontend layer.

## Scope overview

goahead has 164 endpoints compiled in. The stock UI only uses 35 of them.
The other 129 include cool features Verizon buried. We port the 35 for
parity and surface the hidden features we actually want.

## Feature set

### Core / feature parity (the 35 stock endpoints the UI uses)
- Home dashboard: signal/battery/WAN/clients overview
- WiFi settings: all 4 SSIDs (primary 2.4G, primary 5G, Guest AP 2 and 3
  -- the guests are latent in QCMAP but not exposed by the stock UI)
- SMS inbox: threaded view
- LAN config / DHCP
- Firmware upgrade (local file + FOTA flow)
- Device info / statistics / system log
- System admin: logout, reboot, factory reset
- Login + language preference

### New features committed (non-hidden, from the earlier shortlist)
- **Display settings page**: screensaver toggle, pixel-art gallery (upload,
  reorder, enable/disable), cycle time, QR behavior.
- **DNS adblock editor**: hosts file management, SIGHUP dnsmasq on apply.
- **Bandwidth history graph** on dashboard (sparkline + larger view page).
- **Named connected clients**: label, note, block toggle.
- **Scheduled Wi-Fi**: on/off by hour / day-of-week.
- **Cell tower info + band lock**: current cell, signal history, force LTE bands.
- **Backup / restore config**: downloadable JSON. Restore is importable --
  one file = clone settings to a second RC400L.
- **Signal history graph**: 1-hour RSSI / RSRP / SINR.
- **WireGuard client**: remote-reach the device without port-forwarding.
- **AT command console**: gated behind an "advanced mode" toggle.
- **API tokens**: for scripted access; replace per-call admin password.
- **Config as code**: the restore-JSON becomes a device inventory format.

### Hidden features we're surfacing (not in the stock UI, but in the firmware)
- **USSD dialer** -- `/action/UssdOrigReq`, `UssdAnswerReq`, `UssdCancelReq`,
  `UssdIndDataReq`. Send `*611*2#` style codes, interact with the carrier
  menu. Big for checking Verizon balance / plan menus from the browser.
- **WiFi station (client) mode** -- `/action/WifiStation{Scan,Connect,
  Disconnect,ConnectedInfo}`, `GetWifiStationInfo`. Device uses someone
  else's WiFi as its WAN uplink. Hotspot-as-travel-repeater.
- **Full SMS write** -- `/action/SendSmsMessage`, `saveMessageToDraft`,
  `DelMessagesByType`, `GetMessagesByType`, `SetMessagesStatuByIDAndType`,
  `GetSmsStatusReport`, `SetSmsStatusReport`. Beyond read-only inbox.
- **Custom APN profiles** -- `/action/AddProfile`, `SetProfile`, `GetProfile`,
  `DeleteProfile`. Works with MVNO or foreign-carrier SIMs if modem allows.
- **Manual network selection** -- `/action/GetNetworkList`, `ManualRegNetwork`,
  `SetNetworkSearchMode`. Scan all cell towers, camp on one.
- **SIP user-agent (self-shipped)** -- the firmware has admin endpoints
  + config schema (`/etc/xml/voice/voice_sip_cfg.xml`, blank) + 9 goahead
  actions (`Get/Set/Modify/DeleteSipaccount`, `Get/SetSipInfos`,
  `Get/SetVoIPAPNInfos`, `GetVoipConnectInfo`) but no SIP stack installed
  and `retcode:109` on every call -- vestigial Qualcomm reference-build
  surface Orbic/Verizon left in. Make it real by shipping pjsua (~1 MB)
  or baresip (~500 KB) in `/data/hacks/bin/`, config at
  `/data/hacks/etc/sip.json`, daemon alongside dropbear. Would turn
  the hotspot into a real SIP endpoint over LTE -- "answer calls on
  your hotspot" and "VoIP trunk through your mobile plan" territory.
  **Low priority / high cool factor; deferred until the goahead port is done.**
- **SIM unlock submission** -- `/action/UnlockSimlock`. For when Verizon
  unlocks the device.
- **Privacy toggles** -- `/action/SetCWMPInfo`, `SetOmadmServerIp`. Disable
  the carrier remote-management channels.
- **WPS PIN control** -- `/action/WifiWpsGeneratePin`, `WifiWpsDefaultPin`.
  Regenerate or disable.
- **Data roaming toggle** -- `/action/{Get,Set}MobileDataRoamingStatus`.
- **Admin username change** -- `/action/ModifyUsername`.
- **Config change audit log** -- `/action/GetConfigLogs`.

### Dropped / deferred
- Bootloader-stage startup animation (needs EDL + aboot flashing).
- Prometheus metrics endpoint.
- Syslog forwarding.
- Webhook on events.
- Full QCMAP replacement.
- CWMP / OMA-DM beyond "disable" toggle.

## UI page map (first cut)

Dashboard, Signal, Clients, Wireless, Guest APs, Display, LAN / DHCP,
DNS + adblock, Firewall, WireGuard, SMS, Logs, Backup / restore,
AT console, Firmware, USSD, WiFi station mode, APN profiles,
Privacy toggles, System admin.

## Build and iterate

- Daily loop: `make`, push binaries + `/data/hacks/web/` tree via
  rsync-over-SSH (dropbear), test on the live device.
- Flashable firmware image is the final packaging step, not a prerequisite
  for iteration.
