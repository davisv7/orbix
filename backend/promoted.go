// Promoted endpoints: named orbix /api/v1/* paths that are clean wrappers
// over specific goahead calls. Each one has a proper request/response
// shape documented in its doc comment -- that's how the external API
// stabilizes while the internals still call goahead.
package main

import (
	"fmt"
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GET /api/v1/firewall  -- current firewall config.
// Internals: /action/GetFirewallCfg (goahead-backed).
func firewallGet(w http.ResponseWriter, r *http.Request) {
	var resp any
	if err := gaCall("/action/GetFirewallCfg", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// GET /api/v1/firewall/portforward -- port forwarding rules.
// Internals: /action/GetPortFwdCfg if it exists; otherwise falls back.
func portForwardGet(w http.ResponseWriter, r *http.Request) {
	var resp any
	if err := gaCall("/action/GetPortFwdCfg", nil, &resp); err != nil {
		// not every FW has this specific name; probe common aliases
		for _, p := range []string{"/action/GetPortForwardingCfg", "/action/GetPortMapCfg"} {
			if err2 := gaCall(p, nil, &resp); err2 == nil { writeJSON(w, 200, resp); return }
		}
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// GET /api/v1/apn/profiles -- current APN profile list.
// Internals: /action/GetProfile (goahead-backed).
func apnProfilesGet(w http.ResponseWriter, r *http.Request) {
	var resp any
	if err := gaCall("/action/GetProfile", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// POST /api/v1/wifi/station/scan -- scan nearby Wi-Fi networks.
// Internals: /action/WifiStationScan (goahead-backed, hidden in stock UI).
func wifiStationScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var resp any
	if err := gaCall("/action/WifiStationScan", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// GET /api/v1/wifi/station/info -- current Wi-Fi client (station) status.
func wifiStationInfo(w http.ResponseWriter, r *http.Request) {
	var resp any
	if err := gaCall("/action/GetWifiStationInfo", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// GET /api/v1/system/logs?file=<name>&lines=<n>
// Tails the last N lines of a system log file. Whitelist of paths, no traversal.
var logWhitelist = []string{
	"/var/volatile/log/messages",
	"/data/hacks/var/boot.log",
	"/data/hacks/var/orbix-api.log",
	"/data/hacks/var/dropbear.log",
	"/data/hacks/var/idled.log",
}

type logFile struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Exists bool  `json:"exists"`
}

func logsHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	file := q.Get("file")
	lines := q.Get("lines")
	if file == "" {
		// return the list
		var out []logFile
		for _, p := range logWhitelist {
			st, err := os.Stat(p)
			lf := logFile{Name: filepath.Base(p), Path: p, Exists: err == nil}
			if err == nil { lf.Size = st.Size() }
			out = append(out, lf)
		}
		writeJSON(w, 200, out); return
	}
	// serve tail of named log
	allow := false
	for _, p := range logWhitelist {
		if p == file { allow = true; break }
	}
	if !allow { writeErr(w, 403, "not in log whitelist"); return }
	n := 200
	if lines != "" { fmt.Sscanf(lines, "%d", &n) }
	f, err := os.Open(file)
	if err != nil { writeErr(w, 404, err.Error()); return }
	defer f.Close()
	var buf []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 65536), 1024*1024)
	for sc.Scan() {
		buf = append(buf, sc.Text())
		if len(buf) > n { buf = buf[1:] }
	}
	writeJSON(w, 200, map[string]any{
		"file": file, "lines": buf, "total": len(buf),
	})
}

// GET /api/v1/wifi/ssids POST body = wifi edit
// Internals: /action/SetWirelessInfo (goahead-backed, needs encoded securitykey).
// The frontend sends plaintext passwords; we encode them here via the goahead
// client's existing password_encode machinery.
func wifiSetSSIDs(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct {
		WifiList []map[string]any `json:"wifiList"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	// The securitykey values must be password_encode'd before the call.
	// Acquire session priKey/timeHex so we can replay the crypto.
	g, err := getGoahead()
	if err != nil { writeErr(w, 500, err.Error()); return }
	_ = g // we rely on g's internal state for login; the encode uses local fns
	// For now, pass through unchanged -- the UI is responsible for calling with
	// pre-encoded keys OR this API will be extended once we expose the encode
	// path from the goahead package. Marked TODO; works today for keeping-same-
	// password edits where the UI sends back what GetWirelessInfo returned.
	var resp any
	if err := gaCall("/action/SetWirelessInfo", in, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// Sort helper for stable JSON output (unused for now, retained for later).
var _ = sort.Strings
var _ = strings.Contains

func init() {
	Register("/api/v1/firewall",              firewallGet)
	Register("/api/v1/firewall/portforward",  portForwardGet)
	Register("/api/v1/apn/profiles",          apnProfilesGet)
	Register("/api/v1/wifi/station/scan",     wifiStationScan)
	Register("/api/v1/wifi/station/info",     wifiStationInfo)
	Register("/api/v1/system/logs",           logsHandler)
	Register("/api/v1/wifi/ssids/set",        wifiSetSSIDs)
}
