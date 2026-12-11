// Logout + factory reset endpoints. Kept here (not in auth.go or
// tokens.go) because factory reset is a system-level op and logout
// crosses the auth and tokens boundaries; separating them reads better.
package main

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
)

// POST /api/v1/auth/logout
//
// Invalidates the session token used to make this request and clears
// the browser cookie. Idempotent — returns 204 if there's nothing to
// do (expired cookie, bearer already revoked, etc).
func authLogoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	tok := tokenFromRequest(r)
	clearSessionCookie(w)
	if tok == "" {
		w.WriteHeader(204); return
	}
	loadTokens()
	tokMu.Lock()
	_, present := tokens[tok]
	if present { delete(tokens, tok); _ = saveTokensLocked() }
	tokMu.Unlock()
	writeJSON(w, 200, map[string]any{"revoked": present})
}

// POST /api/v1/system/factory-reset  {confirm: "FACTORY_RESET"}
//
// Wraps QCMAP_CLI's "Restore Factory Default Settings" option
// (MobileAP Configuration > 7). The device REBOOTS after the reset
// so the 202 returns before the teardown actually lands.
//
// Destructive: wipes QCMAP state (APN profiles, WiFi SSIDs, firewall,
// etc). Our /data/hacks/* tree is on a separate partition and survives,
// so orbix-api and dropbear come back on boot. The admin password in
// auth.txt is persistent across reboots so login still works.
//
// Requires an exact confirm string in the body to prevent accidental
// invocation via a curl typo.
func factoryResetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Confirm string `json:"confirm"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if in.Confirm != "FACTORY_RESET" {
		writeErr(w, 400, `missing confirm="FACTORY_RESET"`); return
	}
	// QCMAP_CLI is interactive. Menu path: 1=MobileAP Config, 7=Restore
	// Factory Default (prompts y/n), then the device reboots on its own.
	cmd := exec.Command("/usr/bin/QCMAP_CLI")
	cmd.Stdin = strings.NewReader("1\n7\ny\n")
	// Fire and forget: the reboot kills us before CombinedOutput returns.
	go func() { _, _ = cmd.CombinedOutput() }()
	writeJSON(w, 202, map[string]any{
		"status": "resetting",
		"via":    "QCMAP_CLI",
		"note":   "device reboots; /data/hacks/* survives",
	})
}

func init() {
	Register("/api/v1/auth/logout",           authLogoutHandler)
	Register("/api/v1/system/factory-reset",  factoryResetHandler)
}
