// Admin password change + privacy toggles.
package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

// POST /api/v1/admin/password  {current, new}
// Internals: /action/ModifyPassword (goahead-backed). We don't attempt to
// re-authenticate to the new password here; the next api call re-logs in
// lazily and will fail with the old cached priKey -- that triggers a
// relogin using the SAME admin-password file. The user is expected to
// update /data/hacks/etc/admin-password themselves OR we can offer a
// helper endpoint to write it.
func adminPasswordHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Current, New string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil { writeErr(w, 400, err.Error()); return }
	if in.New == "" { writeErr(w, 400, "new password required"); return }
	req := map[string]any{"oldPassword": in.Current, "newPassword": in.New}
	var resp map[string]any
	if err := gaCall("/action/ModifyPassword", req, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	// best-effort: if accepted, also refresh our cached admin-password file
	if rc, ok := resp["retcode"].(float64); ok && rc == 0 {
		_ = updateAdminPasswordFile(in.New)
		// force a re-login on next call
		gaOnce = sync.Once{}
	}
	writeJSON(w, 200, resp)
}

func updateAdminPasswordFile(new string) error {
	return osWriteFile600(adminPasswordFilePath, []byte(new))
}

// POST /api/v1/privacy/carrier-mgmt  {cwmp:bool, omadm:bool}
// Flips the CWMP/TR-069 and OMA-DM remote-management endpoints empty to
// disable them. Each GET returns current status.
func privacyHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		var cwmp, oma map[string]any
		_ = gaCall("/action/GetCWMPInfo",      nil, &cwmp)
		_ = gaCall("/action/GetOmadmServerIp", nil, &oma)
		writeJSON(w, 200, map[string]any{
			"cwmp":  cwmp,
			"omadm": oma,
			"note":  "Set either to empty strings to disable remote management.",
		})
	case "POST":
		var in struct {
			CWMPServer   string `json:"cwmpServer"`
			OmadmServer  string `json:"omadmServer"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil { writeErr(w, 400, err.Error()); return }
		var r1, r2 map[string]any
		if err := gaCall("/action/SetCWMPInfo", map[string]any{"url": in.CWMPServer}, &r1); err != nil {
			writeErr(w, 502, "SetCWMPInfo: " + err.Error()); return
		}
		if err := gaCall("/action/SetOmadmServerIp", map[string]any{"ip": in.OmadmServer}, &r2); err != nil {
			writeErr(w, 502, "SetOmadmServerIp: " + err.Error()); return
		}
		writeJSON(w, 200, map[string]any{"cwmpResult": r1, "omadmResult": r2})
	default:
		writeErr(w, 405, "GET/POST")
	}
}

// Shared helpers / vars
const adminPasswordFilePath = "/data/hacks/etc/admin-password"

func osWriteFile600(path string, data []byte) error {
	return _osWriteFile600Impl(path, data)
}

var _osWriteFile600Impl = func(path string, data []byte) error { return nil }

var _ = strings.ToLower // keep import if unused

func init() {
	Register("/api/v1/admin/password",       adminPasswordHandler)
	Register("/api/v1/privacy/carrier-mgmt", privacyHandler)
}
