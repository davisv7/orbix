// WPS PIN control + SIM unlock + WiFi station mode (native IPC).
//
// Captured via LD_PRELOAD trace of goahead calling cpe_daemon; see
// qcmap-bridge/captures and project_orbix_ipcs_protocol memory.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/davisv7/orbix/backend/ipcs"
)

// GET /api/v1/wifi/wps
// Returns the WPS enabled flag per cpe_daemon.
func wpsGetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" { writeErr(w, 405, "GET only"); return }
	ir, err := ipcs.Call(&ipcs.ReqWifiWpsGet, 3*time.Second)
	if err != nil { writeErr(w, 502, err.Error()); return }
	writeJSON(w, 200, ipcs.DecodeWifiWpsGet(ir.Payload))
}

// POST /api/v1/wifi/wps/pin  {action: "generate"|"default"}
// generate -> new random PIN; default -> factory PIN.
func wpsPinHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Action string `json:"action"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	var req *ipcs.Request
	switch in.Action {
	case "generate": req = &ipcs.ReqWifiWpsGeneratePin
	case "default":  req = &ipcs.ReqWifiWpsDefaultPin
	default: writeErr(w, 400, `action must be "generate" or "default"`); return
	}
	ir, err := ipcs.Call(req, 3*time.Second)
	if err != nil { writeErr(w, 502, err.Error()); return }
	writeJSON(w, 200, ipcs.DecodeWifiWpsPin(ir.Payload))
}

// GET /api/v1/sim/unlock-status
//
// Probes cpe_daemon's SIM unlock state. The matching Set-style
// (submit-the-unlock-key) request shape couldn't be captured without
// an actual locked SIM, so this endpoint is read-only for now; a
// future capture on a SIM-locked test device would fill in the Set.
func simUnlockStatusHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" { writeErr(w, 405, "GET only"); return }
	ir, err := ipcs.Call(&ipcs.ReqUnlockSimlockProbe, 3*time.Second)
	if err != nil { writeErr(w, 502, err.Error()); return }
	writeJSON(w, 200, map[string]any{
		"source":  "ipcs-direct",
		"rawHex":  fmt.Sprintf("%x", ir.Payload),
		"note":    "Set-style unlock submission needs capture on a locked SIM",
	})
}

// GET /api/v1/wifi/station/connected-info
// Returns cpe_daemon's view of the current station-mode association.
// Status=0 everywhere on this test device because it isn't acting as
// a station client right now; the shape passes through regardless.
func stationConnectedInfoHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" { writeErr(w, 405, "GET only"); return }
	ir, err := ipcs.Call(&ipcs.ReqWifiStationConnectedInfo, 5*time.Second)
	if err != nil { writeErr(w, 502, err.Error()); return }
	writeJSON(w, 200, map[string]any{
		"source": "ipcs-direct",
		"rawHex": fmt.Sprintf("%x", ir.Payload),
		"strings": extractAsciiRuns(ir.Payload, 4),
	})
}

// POST /api/v1/wifi/station/disconnect
// Fire-and-forget disconnect; 0-byte response.
func stationDisconnectHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	if _, err := ipcs.Call(&ipcs.ReqWifiStationDisconnect, 5*time.Second); err != nil {
		// Debounce: an already-disconnected station returns retcode 103
		// in goahead, which can surface here as a timeout or bad-magic
		// rather than a clean 0-length response. Log + 502.
		log.Printf("station disconnect: %v", err)
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, map[string]any{"source": "ipcs-direct", "disconnected": true})
}

func init() {
	Register("/api/v1/wifi/wps",                       wpsGetHandler)
	Register("/api/v1/wifi/wps/pin",                   wpsPinHandler)
	Register("/api/v1/sim/unlock-status",              simUnlockStatusHandler)
	Register("/api/v1/wifi/station/connected-info",    stationConnectedInfoHandler)
	Register("/api/v1/wifi/station/disconnect",        stationDisconnectHandler)
}
