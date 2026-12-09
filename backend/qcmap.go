// qcmap_bridge subprocess driver: talks to the device's QCMAP IPC
// client library (libqcmap_client.so) via a small ARMv7 C++ helper
// we cross-compile. See qcmap-bridge/ in this repo for the helper.
//
// Each call forks /data/hacks/bin/qcmap_bridge with the subcommand and
// decodes the one-line JSON it emits. A single shared mutex serializes
// callers; the bridge itself opens its own QCMAP_Client per invocation
// and tears it down on _exit().
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

const qcmapBridgePath = "/data/hacks/bin/qcmap_bridge"

var qcmapMu sync.Mutex

type bridgeResp struct {
	OK          bool   `json:"ok"`
	RC          int    `json:"rc"`
	Err         uint32 `json:"err"`
	Allowed     *uint8 `json:"allowed,omitempty"`
	Enabled     *uint8 `json:"enabled,omitempty"`
	PktsAllowed *uint8 `json:"pktsAllowed,omitempty"`
	V4          *uint8 `json:"v4,omitempty"`
	V6          *uint8 `json:"v6,omitempty"`
	State       *uint8 `json:"state,omitempty"`
}

// qcmapCall invokes the bridge with the given subcommand and args.
func qcmapCall(sub string, args ...string) (*bridgeResp, error) {
	qcmapMu.Lock(); defer qcmapMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, qcmapBridgePath, append([]string{sub}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("qcmap_bridge %s: %w (stdout=%q)", sub, err, string(out))
	}
	var r bridgeResp
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("qcmap_bridge %s: bad JSON: %w (raw=%q)", sub, err, string(out))
	}
	if !r.OK {
		return &r, fmt.Errorf("qcmap_bridge %s: rc=%d err=%d", sub, r.RC, r.Err)
	}
	return &r, nil
}

// qcmapWWANStatus returns the (v4, v6) connection-state enums reported
// by QCMAP_Client::GetWWANStatus. Opaque uint8 values; 2 ≈ connected,
// other values mean various transitional / error states. We expose
// them raw so the handler can map to the UI's DialStatus field.
func qcmapWWANStatus() (v4, v6 uint8, err error) {
	r, e := qcmapCall("get-wwan-status")
	if e != nil { return 0, 0, e }
	if r.V4 == nil || r.V6 == nil { return 0, 0, errors.New("qcmap_bridge get-wwan-status: missing v4/v6") }
	return *r.V4, *r.V6, nil
}

// qcmapRoaming returns whether data roaming is allowed. Shadows the
// stock /action/GetMobileConnectionInfo.roamingstatus field.
func qcmapRoaming() (allowed bool, err error) {
	r, e := qcmapCall("get-roaming")
	if e != nil { return false, e }
	if r.Allowed == nil { return false, errors.New("missing allowed") }
	return *r.Allowed == 1, nil
}
