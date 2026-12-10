// Decoders for cpe_daemon's binary response payloads. Each matches
// the goahead JSON shape for the corresponding /action/*, so UI
// consumers don't see the backend switch.
//
// Struct layouts were figured out by: firing the endpoint, dumping
// the raw hex, cross-referencing with goahead's JSON for the same
// call. Offsets below are documented; when a firmware update shifts
// them, this is the only file that needs editing.
package ipcs

import (
	"bytes"
	"encoding/binary"
)

// DecodeProfileList parses a GetProfile (/action/GetProfile) response.
//
// Layout observed on the RC400L (2888 bytes total, 20 slots x 144 B
// each plus a 4-byte curid):
//
//   [0]   u32 curid  (which profile is active)
//   [4+k*144]
//     [+0   .. +96)  profileName   (null-terminated, 96-byte slot)
//     [+96  .. +136) apn           (null-terminated, 40-byte slot)
//     [+136 .. +140) iptype        (u32; 4 = IPv4, 6 = IPv6, 10 = IPv4v6)
//     [+140 .. +144) unknown       (not authmode -- cpe_daemon writes
//                                   a monotonically-increasing value
//                                   here for every profile we Add, so
//                                   it's likely an internal slot ID)
//
// password + username slots are zero on our device. authmode we send
// in the Set payload goes to a different cpe_daemon field entirely;
// GetProfile doesn't surface it here. Emit authmode=0 by default and
// let callers override if they're caching state above us.
func DecodeProfileList(payload []byte) map[string]any {
	if len(payload) < 4 {
		return map[string]any{"retcode": -1, "profileList": []any{}}
	}
	curid := binary.LittleEndian.Uint32(payload[0:4])
	var profiles []map[string]any
	for slot := 0; ; slot++ {
		base := 4 + slot*144
		if base+144 > len(payload) { break }
		name := readCString(payload[base : base+96])
		if name == "" { continue }
		apn    := readCString(payload[base+96 : base+136])
		iptype := uint32At(payload, base+136)
		profiles = append(profiles, map[string]any{
			"index":       slot + 1,
			"profilename": name,
			"apn":         apn,
			"iptype":      iptype,
			"authmode":    uint32(0),
			"readonly":    0,
			"username":    "",
			"password":    "",
		})
	}
	return map[string]any{
		"retcode":     0,
		"curid":       curid,
		"profileList": profiles,
	}
}

// DecodeMobileConnectionInfo parses GetMobileConnectionInfo. Returns
// just the two top-level status bytes we currently care about.
// datastatus and roamingstatus are the first two u32s.
func DecodeMobileConnectionInfo(payload []byte) map[string]any {
	out := map[string]any{"retcode": 0}
	if len(payload) >= 4 { out["datastatus"]    = binary.LittleEndian.Uint32(payload[0:4]) }
	if len(payload) >= 8 { out["roamingstatus"] = binary.LittleEndian.Uint32(payload[4:8]) }
	return out
}

// DecodeWirelessInfo parses GetWirelessInfo. Response is 304 bytes:
// an 8-byte header + two 152-byte SSID slots. Each slot is stale
// stack-contaminated (goahead's buffer isn't zeroed between calls),
// so most u32 fields land in roughly the last quarter of each slot.
// We extract SSID + plaintext key by fixed offset and scan for the
// semantic u32 fields in the tail.
//
// Layout (per slot, base = 8 + slot*152):
//   [+0  .. +32)   ssid                  (null-terminated)
//   [+40 .. +72)   securitykey plaintext (null-terminated; cpe_daemon
//                   stores the WiFi password in cleartext here,
//                   unlike goahead's HTTP which obfuscates it)
//   [+88 .. +152)  stale stack + u32 fields: securitymode, mode,
//                   broadcast, sleeptime, maxuser, ssidstatus
func DecodeWirelessInfo(payload []byte) map[string]any {
	// Slot bases for the 2-radio configuration on this firmware.
	bases := []int{8, 160}
	// Fixed per-slot offsets (relative to base) for the semantic u32
	// fields, derived by cross-referencing hex dumps against goahead's
	// JSON. Slots are ~152 bytes including trailing padding.
	const (
		offSSID         = 0
		offKey          = 40
		offSecurityMode = 108
		offMode         = 112
		offBroadcast    = 124
		offSleeptime    = 128
		offMaxUser      = 132
		offSSIDStatus   = 148
	)
	var list []map[string]any
	for _, base := range bases {
		if base+offKey+32 > len(payload) { break }
		ssid := readCString(payload[base+offSSID : base+32])
		if ssid == "" { continue }
		slot := uint32(0); if base >= 160 { slot = 1 }
		list = append(list, map[string]any{
			"ssid":         ssid,
			"securitykey":  readCString(payload[base+offKey : base+72]),
			"band":         slot,
			"freqband":     slot,
			"securitymode": uint32At(payload, base+offSecurityMode),
			"mode":         uint32At(payload, base+offMode),
			"broadcast":    uint32At(payload, base+offBroadcast),
			"sleeptime":    uint32At(payload, base+offSleeptime),
			"maxuser":      uint32At(payload, base+offMaxUser),
			"ssidstatus":   uint32At(payload, base+offSSIDStatus),
			"bandwidth":    0,
			"channel":      0,
			"wmmenable":    0,
			"apisolate":    0,
		})
	}
	return map[string]any{"retcode": 0, "wifiList": list}
}

// DecodePinManageStatus parses the 20-byte GetPinManageStatus response.
// Observed layout:
//   [0..4)   simStatus    (u32)   1 = present
//   [4..8)   (reserved)
//   [8..12)  pinTimes     (u32)   remaining PIN tries
//   [12..16) (reserved)
//   [16..20) pukTimes     (u32)   remaining PUK tries
func DecodePinManageStatus(payload []byte) map[string]any {
	out := map[string]any{"retcode": 0}
	if len(payload) >= 20 {
		out["simStatus"] = uint32At(payload, 0)
		out["pinTimes"]  = uint32At(payload, 8)
		out["pukTimes"]  = uint32At(payload, 16)
	}
	return out
}

// DecodeDialStatus: 4-byte response, single u32 status code.
// Observed values: 100004 = connected / registered on LTE.
func DecodeDialStatus(payload []byte) map[string]any {
	if len(payload) < 4 {
		return map[string]any{"retcode": -1}
	}
	return map[string]any{"retcode": 0, "status": uint32At(payload, 0)}
}

// DecodeInternetMode: 400-byte response. Mode at offset 12.
// Observed: mode=4 for LTE.
func DecodeInternetMode(payload []byte) map[string]any {
	if len(payload) < 16 {
		return map[string]any{"retcode": -1}
	}
	return map[string]any{"retcode": 0, "mode": uint32At(payload, 12)}
}

// DecodeWifiWpsGet: 4-byte response. The returned u32 at +0 is the WPS
// enabled flag (1 = on, 0 = off), confirmed against goahead's JSON for
// the same call which returned {"status": 1, "retcode": 0}.
func DecodeWifiWpsGet(payload []byte) map[string]any {
	out := map[string]any{"retcode": 0, "status": uint32(0)}
	if len(payload) >= 4 { out["status"] = uint32At(payload, 0) }
	return out
}

// DecodeWifiWpsPin: 9-byte response for GeneratePin / DefaultPin. We
// haven't RE'd the full layout, but the PIN is ASCII-numeric and the
// response is small; scan for a digit run.
func DecodeWifiWpsPin(payload []byte) map[string]any {
	out := map[string]any{"retcode": 0}
	var digits []byte
	for _, b := range payload {
		if b >= '0' && b <= '9' { digits = append(digits, b) }
	}
	if len(digits) >= 4 { out["pin"] = string(digits) }
	return out
}

// DecodeWifiStationScan: 884-byte response for /action/WifiStationScan.
// Only two facts are pinned from the one available capture (1 AP in
// range, shim capped at 128 bytes so most of the payload is invisible):
//
//   [+0..+4) scanCount (u32)
//   first entry's SSID starts at +76, null-terminated
//
// Entry stride and the position of the 2..N'th entry are unknown. A
// previous attempt hard-coded a 7-slot x 116-byte layout from divisor
// math; that was a guess — real WiFi scans routinely return more than
// 7 neighbors. Reverted to extracting only the first visible SSID
// until a multi-AP capture (with the 1024-byte shim) lands.
//
// What a multi-AP capture unblocks:
//   - real entry stride (count distance between two SSIDs in the hex)
//   - BSSID / security / channel / RSSI field offsets within an entry
//   - whether scanCount means "slots used" or "max slots"
func DecodeWifiStationScan(payload []byte) map[string]any {
	out := map[string]any{"retcode": 0, "scanCount": uint32(0), "stations": []map[string]any{}}
	if len(payload) < 4 { return out }
	out["scanCount"] = uint32At(payload, 0)
	const firstSSIDOff = 76
	if firstSSIDOff+32 <= len(payload) {
		if ssid := readCString(payload[firstSSIDOff : firstSSIDOff+32]); ssid != "" {
			out["stations"] = []map[string]any{{"ssid": ssid}}
		}
	}
	return out
}

// DecodeWifiStationInfo: 560-byte response for /action/GetWifiStationInfo.
// Our only capture was taken while the station wasn't associated, so
// the payload was all zero past the task header -- no offsets pinnable.
// We return connected=false whenever the first 32 bytes are zero and
// fall back to raw strings otherwise. Finish this when we have a
// capture of a station in the associated state.
func DecodeWifiStationInfo(payload []byte) map[string]any {
	out := map[string]any{"retcode": 0, "connected": false}
	if len(payload) < 32 { return out }
	allZero := true
	for _, b := range payload[:32] { if b != 0 { allZero = false; break } }
	if allZero { return out }
	out["connected"] = true
	return out
}

// DecodeWirelessNetworkInfo: 284-byte response.
// NetworkType at +4 confirmed by capture (value 4 = LTE, matches the
// InternetMode reading on the same device). VoLTE + NetworkDetail
// offsets lie past the LD_PRELOAD trace's 128-byte display cutoff —
// grab a fresh capture with a bigger hex-print buffer, then pin them
// here. Until then they return 0, matching the field defaults the UI
// already handles.
func DecodeWirelessNetworkInfo(payload []byte) map[string]any {
	out := map[string]any{"retcode": 0, "networkType": uint32(0), "volteStatus": uint32(0), "networkDetailType": uint32(0)}
	if len(payload) >= 8 {
		out["networkType"] = uint32At(payload, 4)
	}
	return out
}

// Avoid unused-import warning.
var _ = bytes.IndexByte

func uint32At(b []byte, off int) uint32 {
	if off+4 > len(b) { return 0 }
	return binary.LittleEndian.Uint32(b[off : off+4])
}

func readCString(b []byte) string {
	i := bytes.IndexByte(b, 0)
	if i < 0 { i = len(b) }
	return string(b[:i])
}
