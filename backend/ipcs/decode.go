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
//   [0]   u32 curid  (which profile is active, 1-based)
//   [4+k*144]
//     [+0   .. +96)  profileName   (null-terminated, 96-byte slot)
//     [+96  .. +136) apn           (null-terminated, 40-byte slot)
//     [+136 .. +140) iptype        (u32)
//     [+140 .. +144) authmode      (u32)
//
// password + username slots are zero on our device; fields are
// emitted as empty strings to match goahead.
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
		auth   := uint32At(payload, base+140)
		profiles = append(profiles, map[string]any{
			"index":       slot + 1,
			"profilename": name,
			"apn":         apn,
			"iptype":      iptype,
			"authmode":    auth,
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
