// Package ipcs is a bare-metal client for cpe_daemon's custom IPC
// protocol on /tmp/MY_SOCKET. It replaces /action/* calls that
// otherwise have to go through goahead's HTTP layer.
//
// Wire protocol (reverse-engineered via LD_PRELOAD trace -- see
// qcmap-bridge/captures/):
//
//   client connects SOCK_STREAM to /tmp/MY_SOCKET per request
//   server -> client:  8 bytes  0a 00 00 00  00 00 00 00
//        (hello / channel ready)
//   client -> server:  8 bytes  14 00 00 00  <u32 payloadLen>
//   client -> server:  44 bytes task header + <payloadLen> bytes payload
//   server -> client:  8 bytes  64 25 f7 b6  <u32 payloadLen>
//        (magic 0xb6f72564)
//   server -> client:  44 bytes task header + <payloadLen> bytes payload
//
// Task header (44 bytes, little-endian):
//   u32 srcTask     : always 6 (goahead task id)
//   u32 dstTask     : target subsystem task (2..5 observed)
//   u32 msgId       : subsystem-specific
//   u32 marker      : 0xffffffff
//   byte[12]        : stale stack bytes from goahead; ignored by server
//   u32 srcEcho     : always 6
//   u32 flag        : usually 0
//   u32 respLen     : expected response payload length
//   u32 reserved    : 0
package ipcs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	socketPath      = "/tmp/MY_SOCKET"
	reqType         = 0x14
	// cpe_daemon's response-frame magic. Two values observed in the
	// wild on the same firmware: 0xb6f72564 from goahead-driven calls
	// in the LD_PRELOAD captures, 0xb6f09564 from orbix-api's direct
	// calls after a cold boot. Byte 0 (0x64) and byte 3 (0xb6) are
	// constant; the middle two bytes apparently track per-connection
	// state we haven't RE'd yet. The payloadLen immediately following
	// is always well-formed, so we accept any magic that preserves
	// those two bytes and falls back to a string-match on either known
	// constant.
	respMagic       = 0xb6f72564
	respMagicAlt    = 0xb6f09564
	srcTaskGoahead  = 6
	taskHeaderBytes = 44
)

// Request names a single IPCS call.
type Request struct {
	DstTask uint32
	MsgID   uint32
	// Expected response payload length. The server seems to use this as
	// a buffer-size hint. Set per-call from the captured value.
	RespLen uint32
	// Optional payload bytes appended after the 44-byte task header.
	Payload []byte
	// UseOpMarker switches the task-header shape for Set-with-payload
	// requests. SetWirelessInfo (dst=5 msg=0x66) writes 0x0f at offset
	// 28; every other observed Set (profile CRUD, login IP writes) keeps
	// offset 28 at srcEcho=6 and writes payloadLen at 32 + 36. Default
	// (false) is the profile/CRUD form.
	UseOpMarker bool
}

// Response from cpe_daemon.
type Response struct {
	TaskHeader [44]byte
	Payload    []byte
}

// Call opens a fresh stream socket, sends the request, reads the response.
func Call(req *Request, timeout time.Duration) (*Response, error) {
	conn, err := net.DialTimeout("unix", socketPath, timeout)
	if err != nil { return nil, fmt.Errorf("dial %s: %w", socketPath, err) }
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout))

	// Server hello (8 bytes, discarded; first byte is 0x0a).
	var hello [8]byte
	if _, err := io.ReadFull(conn, hello[:]); err != nil {
		return nil, fmt.Errorf("read hello: %w", err)
	}

	// Request frame header.
	var frame [8]byte
	binary.LittleEndian.PutUint32(frame[0:4], reqType)
	binary.LittleEndian.PutUint32(frame[4:8], uint32(len(req.Payload)))
	if _, err := conn.Write(frame[:]); err != nil {
		return nil, fmt.Errorf("write frame: %w", err)
	}

	// 44-byte task header + optional payload.
	body := make([]byte, taskHeaderBytes+len(req.Payload))
	binary.LittleEndian.PutUint32(body[0:4],   srcTaskGoahead)
	binary.LittleEndian.PutUint32(body[4:8],   req.DstTask)
	binary.LittleEndian.PutUint32(body[8:12],  req.MsgID)
	binary.LittleEndian.PutUint32(body[12:16], 0xffffffff)
	// 12 bytes offset 16-27 left as zero (stale stack in goahead; server ignores)
	if len(req.Payload) > 0 {
		if req.UseOpMarker {
			// SetWirelessInfo-style:
			//   [28]: 0x0f (Set-op marker)
			//   [32]: payload length
			binary.LittleEndian.PutUint32(body[28:32], 0x0f)
			binary.LittleEndian.PutUint32(body[32:36], uint32(len(req.Payload)))
		} else {
			// Profile-CRUD-style: same as Get shape (srcEcho=6 at +28)
			// but [32] holds payload length and response is 0-byte.
			binary.LittleEndian.PutUint32(body[28:32], srcTaskGoahead)
			binary.LittleEndian.PutUint32(body[32:36], uint32(len(req.Payload)))
		}
	} else {
		// Get: srcEcho=6 at +28, respLen at +36.
		binary.LittleEndian.PutUint32(body[28:32], srcTaskGoahead)
		binary.LittleEndian.PutUint32(body[36:40], req.RespLen)
	}
	copy(body[44:], req.Payload)
	if _, err := conn.Write(body); err != nil {
		return nil, fmt.Errorf("write body: %w", err)
	}

	// Response frame header.
	if _, err := io.ReadFull(conn, frame[:]); err != nil {
		return nil, fmt.Errorf("read resp frame: %w", err)
	}
	magic := binary.LittleEndian.Uint32(frame[0:4])
	if magic != respMagic && magic != respMagicAlt {
		// The top and bottom bytes seem constant across variants
		// (0xb6 at [3], 0x64 at [0]); the middle two bytes apparently
		// track per-connection state we haven't RE'd. Accept any frame
		// that preserves the sentinel bytes.
		if frame[0] != 0x64 || frame[3] != 0xb6 {
			return nil, fmt.Errorf("bad resp magic %#x", magic)
		}
	}
	payloadLen := binary.LittleEndian.Uint32(frame[4:8])
	totalLen := taskHeaderBytes + int(payloadLen)

	// Read full response body.
	respBuf := make([]byte, totalLen)
	if _, err := io.ReadFull(conn, respBuf); err != nil {
		return nil, fmt.Errorf("read resp body: %w", err)
	}

	resp := &Response{Payload: respBuf[taskHeaderBytes:]}
	copy(resp.TaskHeader[:], respBuf[:taskHeaderBytes])
	return resp, nil
}

// Known-good request shapes captured from LD_PRELOAD traces of
// goahead talking to cpe_daemon. Each dst/msgid/resplen triple
// is a goahead /action/* equivalent; we treat them as magic
// numbers until we fully RE the dispatch table.
var (
	ReqGetProfile              = Request{DstTask: 4, MsgID: 0,      RespLen: 0xb48}
	ReqGetWirelessInfo         = Request{DstTask: 5, MsgID: 0x64,   RespLen: 0x130}
	ReqGetWifiStationInfo      = Request{DstTask: 2, MsgID: 0x1791, RespLen: 0x230}
	ReqWifiStationScan         = Request{DstTask: 5, MsgID: 0x14,   RespLen: 0x374}
	// GetMobileConnectionInfo returns the big struct with
	// roamingstatus, datastatus, profileList, etc.
	ReqGetMobileConnInfo       = Request{DstTask: 4, MsgID: 0xf,    RespLen: 0xb50}
	// cellular/info sub-calls (RE'd from LD_PRELOAD trace):
	ReqGetPinManageStatus      = Request{DstTask: 3, MsgID: 0x31,   RespLen: 0x14}
	ReqGetDialStatus           = Request{DstTask: 4, MsgID: 0x5,    RespLen: 0x4}
	ReqGetInternetMode         = Request{DstTask: 2, MsgID: 0x1775, RespLen: 0x190}
	ReqGetWirelessNetworkInfo  = Request{DstTask: 3, MsgID: 0x20,   RespLen: 0x11c}
	// WPS + SIM unlock + WiFi station mode (RE'd via LD_PRELOAD trace).
	// These are the Get-style shapes captured; the Set-style request
	// layout for UnlockSimlock and WifiStationConnect couldn't be
	// captured because goahead rejected our dummy inputs with retcode
	// 101 before actually calling cpe_daemon.
	ReqWifiWpsGet              = Request{DstTask: 5, MsgID: 0xf,    RespLen: 0x4}
	ReqWifiWpsGeneratePin      = Request{DstTask: 5, MsgID: 0x10,   RespLen: 0x9}
	ReqWifiWpsDefaultPin       = Request{DstTask: 5, MsgID: 0x11,   RespLen: 0x9}
	ReqUnlockSimlockProbe      = Request{DstTask: 3, MsgID: 0x62,   RespLen: 0x8}
	ReqWifiStationConnectedInfo = Request{DstTask: 5, MsgID: 0x17,  RespLen: 0xfc}
	ReqWifiStationDisconnect   = Request{DstTask: 5, MsgID: 0x16,   RespLen: 0}
)

// SetDataRoaming is a Set request: payload is the 4-byte allowed flag.
func SetDataRoaming(allowed bool) *Request {
	payload := []byte{0, 0, 0, 0}
	if allowed { payload[0] = 1 }
	return &Request{DstTask: 4, MsgID: 0x9, RespLen: 0, Payload: payload}
}

// APNProfile is one user-facing APN profile slot for the Add/Set calls.
// Password is sent to cpe_daemon in plaintext -- the password_encode
// obfuscation goahead does is HTTP-layer only.
type APNProfile struct {
	Index       uint32 // 0 for Add; actual slot index for Set/Delete
	ProfileName string // <= 31 chars
	Username    string
	Password    string
	APN         string // <= 31 chars
	AuthMode    uint32 // 0 = none, 1 = PAP, 2 = CHAP
	IPType      uint32 // 4 = IPv4, 6 = IPv6, 10 = IPv4v6
}

// payload layout (144 bytes), confirmed by LD_PRELOAD capture of
// /action/AddProfile + /action/SetProfile + /action/DeleteProfile:
//
//   [+0..+4)    index (u32; 0 for Add, slot# for Set/Delete)
//   [+4..+36)   profileName[32] null-terminated
//   [+36..+68)  username[32]
//   [+68..+100) password[32]
//   [+100..+132) apn[32]
//   [+132..+136) authMode (u32)
//   [+136..+140) reserved (zero in all captures)
//   [+140..+144) iptype (u32)
func buildProfilePayload(p APNProfile) []byte {
	buf := make([]byte, 144)
	binary.LittleEndian.PutUint32(buf[0:4], p.Index)
	copyCString(buf[4:36],   p.ProfileName)
	copyCString(buf[36:68],  p.Username)
	copyCString(buf[68:100], p.Password)
	copyCString(buf[100:132], p.APN)
	binary.LittleEndian.PutUint32(buf[132:136], p.AuthMode)
	binary.LittleEndian.PutUint32(buf[140:144], p.IPType)
	return buf
}

// AddProfile: dstTask=4, msgId=2, response is 44 bytes of task header
// with no payload. Server accepts index=0 and allocates the next slot.
func AddProfile(p APNProfile) *Request {
	p.Index = 0
	return &Request{DstTask: 4, MsgID: 2, Payload: buildProfilePayload(p)}
}

// SetProfile: dstTask=4, msgId=1. Caller must provide a non-zero Index.
func SetProfile(p APNProfile) *Request {
	return &Request{DstTask: 4, MsgID: 1, Payload: buildProfilePayload(p)}
}

// DeleteProfile: dstTask=4, msgId=3. Only Index is read by the server;
// the rest of the payload is zero in the captured bytes.
func DeleteProfile(index uint32) *Request {
	return &Request{DstTask: 4, MsgID: 3, Payload: buildProfilePayload(APNProfile{Index: index})}
}

// WifiSSID is one user-facing WiFi slot in a SetWirelessInfo call.
// Zero fields mean "leave at default" (e.g. securitymode=0 is treated
// as "unchanged" and maps to WPA2 by cpe_daemon's own default).
type WifiSSID struct {
	SSID         string
	SecurityKey  string
	SecurityMode uint32
	Mode         uint32
	Broadcast    uint32
	Sleeptime    uint32
	MaxUser      uint32
}

// SetWirelessInfo builds the 304-byte SetWirelessInfo payload for
// 2 SSID slots. Field offsets per slot (verified by byte-diff of
// the captured goahead write):
//
//   slot 0 at payload offset 8 (152 bytes):
//     +0   ssid[32]
//     +40  securitykey[32] plaintext
//     +108 securitymode (u32)
//     +112 mode         (u32)
//     +124 broadcast    (u32)
//     +128 sleeptime    (u32)
//     +132 maxuser      (u32)
//     +144 enabled      (u32, 1 = SSID broadcast on)
//
//   slot 1 at payload offset 160 (144 bytes; fields +4 from slot 0):
//     +0   ssid[32]
//     +36  enabled      (u32, 1 = SSID broadcast on)
//     +40  securitykey[32]
//     +116 securitymode (u32)
//     +120 mode         (u32)
//     +132 broadcast    (u32)
//     +136 sleeptime    (u32)
//     +140 maxuser      (u32)
func SetWirelessInfo(slots [2]WifiSSID) *Request {
	payload := make([]byte, 304)
	binary.LittleEndian.PutUint32(payload[4:8], 1)
	// Slot 0: fieldsOff=108, enabledOff=144
	writeSlot0(payload, 8, slots[0])
	// Slot 1: fieldsOff=116, enabledOff=36
	writeSlot1(payload, 160, slots[1])
	return &Request{DstTask: 5, MsgID: 0x66, RespLen: 0x130, Payload: payload, UseOpMarker: true}
}

func writeSlot0(payload []byte, base int, s WifiSSID) {
	copyCString(payload[base:base+32], s.SSID)
	copyCString(payload[base+40:base+72], s.SecurityKey)
	binary.LittleEndian.PutUint32(payload[base+108:], s.SecurityMode)
	binary.LittleEndian.PutUint32(payload[base+112:], s.Mode)
	binary.LittleEndian.PutUint32(payload[base+124:], s.Broadcast)
	binary.LittleEndian.PutUint32(payload[base+128:], s.Sleeptime)
	binary.LittleEndian.PutUint32(payload[base+132:], s.MaxUser)
	binary.LittleEndian.PutUint32(payload[base+144:], 1) // enabled
}

func writeSlot1(payload []byte, base int, s WifiSSID) {
	copyCString(payload[base:base+32], s.SSID)
	binary.LittleEndian.PutUint32(payload[base+36:], 1) // enabled flag BEFORE the key
	copyCString(payload[base+40:base+72], s.SecurityKey)
	binary.LittleEndian.PutUint32(payload[base+116:], s.SecurityMode)
	binary.LittleEndian.PutUint32(payload[base+120:], s.Mode)
	binary.LittleEndian.PutUint32(payload[base+132:], s.Broadcast)
	binary.LittleEndian.PutUint32(payload[base+136:], s.Sleeptime)
	binary.LittleEndian.PutUint32(payload[base+140:], s.MaxUser)
}

func copyCString(dst []byte, src string) {
	n := len(src); if n >= len(dst) { n = len(dst) - 1 }
	copy(dst, src[:n])
	dst[n] = 0
}

// ErrNotImplemented is returned for IPC methods whose request shape
// hasn't been captured yet.
var ErrNotImplemented = errors.New("ipcs: request shape not captured")
