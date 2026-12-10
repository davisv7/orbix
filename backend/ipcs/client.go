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
	respMagic       = 0xb6f72564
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

	// Server hello (8 bytes, discarded).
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
		// Observed SET header shape:
		//   [28]: 0x0f (Set-op marker, not srcEcho like Get)
		//   [32]: u32 payload length
		//   [36]: 0 (respLen is in the wire frame for Sets)
		binary.LittleEndian.PutUint32(body[28:32], 0x0f)
		binary.LittleEndian.PutUint32(body[32:36], uint32(len(req.Payload)))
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
	if magic != respMagic {
		return nil, fmt.Errorf("bad resp magic %#x", magic)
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
)

// SetDataRoaming is a Set request: payload is the 4-byte allowed flag.
func SetDataRoaming(allowed bool) *Request {
	payload := []byte{0, 0, 0, 0}
	if allowed { payload[0] = 1 }
	return &Request{DstTask: 4, MsgID: 0x9, RespLen: 0, Payload: payload}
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
	return &Request{DstTask: 5, MsgID: 0x66, RespLen: 0x130, Payload: payload}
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
