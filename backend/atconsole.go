// AT command console: thin HTTP wrapper over at.go's native /dev/smd7
// bidirectional transport. Replaces the earlier shell-based attempt
// that never actually captured modem responses.
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"
)

type atReq struct {
	Command string `json:"command"`
}
type atResp struct {
	Command  string `json:"command"`
	Response string `json:"response"`
	Elapsed  string `json:"elapsed"`
	Error    string `json:"error,omitempty"`
}

func init() {
	if v := os.Getenv("ORBIX_AT_DEVICE"); v != "" { atDevice = v }
	Register("/api/v1/at/exec", atExec)
}

func atExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in atReq
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	cmd := strings.TrimSpace(in.Command)
	if cmd == "" { writeErr(w, 400, "command required"); return }
	t0 := time.Now()
	raw, err := atRunRaw(cmd, 3*time.Second)
	out := atResp{Command: cmd, Response: raw, Elapsed: time.Since(t0).String()}
	if err != nil { out.Error = err.Error() }
	writeJSON(w, 200, out)
}
