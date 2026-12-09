// AT command console: sends AT commands to the modem via QMI atfwd path.
// We shell out to a small helper (atcmd) that writes an AT command and
// reads the response. Since the device has /usr/bin/atfwd_test but no
// generic "atcmd" binary, we drive atfwd_test with piped stdin OR go
// through /dev/smd channels. For the first cut we use sh -c with echo
// to /dev/smd7 (the modem AT channel on MDM9x07 is typically smd7) and
// read the response back. This is a reasonable first pass; we'll
// refine the transport once we observe the actual response shape.
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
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

// atChannel is the SMD device for modem AT. /dev/smd7 is the common
// MDM9x07 modem AT channel; override via env ORBIX_AT_DEVICE.
func atChannel() string {
	if v := os.Getenv("ORBIX_AT_DEVICE"); v != "" { return v }
	return "/dev/smd7"
}

func atExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in atReq
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	cmd := strings.TrimSpace(in.Command)
	if cmd == "" { writeErr(w, 400, "command required"); return }
	if !strings.HasPrefix(strings.ToUpper(cmd), "AT") {
		cmd = "AT" + cmd
	}
	// Use sh -c so we can tee stdin and have the kernel driver echo results.
	// Fallback approach: write with timeout, read with timeout, join.
	// The simplest working pattern on this family is 'microcom -t' style;
	// absent that, we do the two-shot: write then read a bounded number of
	// lines from the same file opened fresh.
	t0 := time.Now()
	dev := atChannel()
	// write cmd + \r
	wCmd := exec.Command("sh", "-c", "printf '%s\\r' \""+cmd+"\" > "+dev)
	if out, err := wCmd.CombinedOutput(); err != nil {
		writeJSON(w, 200, atResp{Command: cmd, Error: "write: " + err.Error() + " " + string(out)}); return
	}
	// read for up to 500ms
	rCmd := exec.Command("sh", "-c", "timeout -t 1 cat "+dev)
	out, _ := rCmd.CombinedOutput()
	resp := strings.TrimSpace(string(out))
	writeJSON(w, 200, atResp{Command: cmd, Response: resp, Elapsed: time.Since(t0).String()})
}

func init() {
	Register("/api/v1/at/exec", atExec)
}
