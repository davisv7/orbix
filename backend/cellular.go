// Cellular / SIM / modem endpoints. All currently goahead-backed; migration
// to native QCMAP_CLI or direct QMI is per-endpoint future work.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"github.com/davisv7/orbix/backend/goahead"
	"github.com/davisv7/orbix/backend/ipcs"
)

var (
	gaOnce sync.Once
	gaClient *goahead.Client
	gaErr error
)

func getGoahead() (*goahead.Client, error) {
	gaOnce.Do(func() {
		// password from /data/hacks/etc/admin-password, chmod 600
		b, err := os.ReadFile("/data/hacks/etc/admin-password")
		if err != nil {
			gaErr = err; return
		}
		pw := strings.TrimRight(string(b), "\n")
		gaClient, gaErr = goahead.New("http://127.0.0.1", "admin", pw)
	})
	return gaClient, gaErr
}

func gaCall(path string, req, resp any) error {
	g, err := getGoahead()
	if err != nil { return err }
	return g.Call(path, req, resp)
}

// --- AT-driven subfields ---
// Parses +CSQ: <rssi>,<ber>. Returns bars 0-5 like the stock UI expects.
func atSignalBars() (int, bool) {
	resp, err := atRun("AT+CSQ", 2*time.Second)
	if err != nil || !strings.Contains(resp, "+CSQ:") { return 0, false }
	i := strings.Index(resp, "+CSQ:")
	rest := resp[i+len("+CSQ:"):]
	if j := strings.IndexByte(rest, ','); j >= 0 { rest = rest[:j] }
	rssi, err := strconv.Atoi(strings.TrimSpace(rest)); if err != nil { return 0, false }
	if rssi == 99 { return 0, true } // unknown
	// Map 0..31 raw to 0..5 bars
	bars := int(float64(rssi) / 31.0 * 5.0)
	if bars > 5 { bars = 5 }
	return bars, true
}

// AT+COPS? -> +COPS: <mode>,<format>,"<operator>",<act>
func atOperator() (string, bool) {
	resp, err := atRun("AT+COPS?", 2*time.Second)
	if err != nil { return "", false }
	i := strings.Index(resp, "\"")
	if i < 0 { return "", false }
	rest := resp[i+1:]
	j := strings.IndexByte(rest, '"')
	if j < 0 { return "", false }
	return rest[:j], true
}

// AT+CREG? -> +CREG: <n>,<stat>[,<lac>,<ci>[,<act>]]
// stat: 0 not reg, 1 reg home, 2 searching, 3 denied, 4 unknown, 5 reg roaming
func atRegStatus() (homeReg, roaming bool, ok bool) {
	resp, err := atRun("AT+CREG?", 2*time.Second)
	if err != nil { return false, false, false }
	i := strings.Index(resp, "+CREG:")
	if i < 0 { return false, false, false }
	rest := resp[i+len("+CREG:"):]
	parts := strings.Split(rest, ",")
	if len(parts) < 2 { return false, false, false }
	stat, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil { return false, false, false }
	return stat == 1, stat == 5, true
}

// AT+CPIN? -> +CPIN: READY | SIM PIN | SIM PUK | NOT READY | ERROR
func atPinState() (code int, ok bool) {
	resp, err := atRun("AT+CPIN?", 2*time.Second)
	if err != nil { return 0, false }
	// Match the stock JS enum: 1 ready, 2 pin required, 3 puk required, 0 unknown
	switch {
	case strings.Contains(resp, "READY"):   return 1, true
	case strings.Contains(resp, "SIM PIN"): return 2, true
	case strings.Contains(resp, "SIM PUK"): return 3, true
	}
	return 0, false
}

// --- cellular info: SIM, dial, signal, operator, battery ---

type cellularInfo struct {
	SimStatus          int    `json:"simStatus"`
	PinStatus          int    `json:"pinStatus"`
	PinTimes           int    `json:"pinTimes"`
	PukTimes           int    `json:"pukTimes"`
	DialStatus         int    `json:"dialStatus"`
	InternetMode       int    `json:"internetMode"`
	OperatorName       string `json:"operatorName"`
	NetworkType        int    `json:"networkType"`
	SignalLevel        int    `json:"signalLevel"`
	RoamStatus         int    `json:"roamStatus"`
	VolteStatus        int    `json:"volteStatus"`
	NetworkDetail      int    `json:"networkDetailType"`
	DataEnabled        bool   `json:"dataEnabled"`
	DataRoamingAllowed bool   `json:"dataRoamingAllowed"`
}

func cellularInfoHandler(w http.ResponseWriter, r *http.Request) {
	var ci cellularInfo
	// --- native AT-driven fields (free of goahead) ---
	if code, ok := atPinState(); ok {
		ci.SimStatus = 1 // SIM present if +CPIN responds
		ci.PinStatus = code
	}
	if bars, ok := atSignalBars(); ok { ci.SignalLevel = bars }
	if op, ok := atOperator(); ok { ci.OperatorName = op }
	if _, roam, ok := atRegStatus(); ok { ci.RoamStatus = 0; if roam { ci.RoamStatus = 1 } }

	// --- goahead for the rest (PIN try counters, dial, internet mode, VoLTE, net-detail) ---
	// We don't overwrite the native AT fields above; only fill ones AT can't give us.
	var pin struct {
		Retcode   int `json:"retcode"`
		SimStatus int `json:"simStatus"`
		PinStatus int `json:"pinStatus"`
		PinTimes  int `json:"pinTimes"`
		PukTimes  int `json:"pukTimes"`
	}
	if err := gaCall("/goform/GetPinManageStatus", nil, &pin); err == nil {
		ci.PinTimes = pin.PinTimes; ci.PukTimes = pin.PukTimes
		if ci.SimStatus == 0 { ci.SimStatus = pin.SimStatus }
		if ci.PinStatus == 0 { ci.PinStatus = pin.PinStatus }
	}
	// DialStatus via goahead -- the qcmap_bridge path exists but
	// service discovery fails on this firmware (/etc/qmi_fw.conf is
	// stripped, so libqmi_cci returns 0 services for QCMAP_MSGR).
	// See qcmap-bridge/README.md for the current status.
	var dial struct {
		Retcode int `json:"retcode"`
		Status  int `json:"status"`
	}
	if err := gaCall("/action/GetDialStatus", nil, &dial); err == nil {
		ci.DialStatus = dial.Status
	}
	var mode struct {
		Retcode int `json:"retcode"`
		Mode    int `json:"mode"`
	}
	if err := gaCall("/action/GetInternetMode", nil, &mode); err == nil {
		ci.InternetMode = mode.Mode
	}
	var wn struct {
		Retcode            int    `json:"retcode"`
		OperatorName       string `json:"operatorName"`
		NetworkType        int    `json:"networkType"`
		SigLevel           int    `json:"sigLevel"`
		RoamStatus         int    `json:"roamStatus"`
		VolteStatus        int    `json:"volteStatus"`
		NetworkDetailType  int    `json:"networkDetailType"`
	}
	if err := gaCall("/action/GetWirelessNetworkInfo", nil, &wn); err == nil {
		if ci.OperatorName == "" { ci.OperatorName = wn.OperatorName }
		ci.NetworkType = wn.NetworkType
		if ci.SignalLevel == 0 { ci.SignalLevel = wn.SigLevel }
		if ci.RoamStatus == 0  { ci.RoamStatus  = wn.RoamStatus }
		ci.VolteStatus = wn.VolteStatus
		ci.NetworkDetail = wn.NetworkDetailType
	}
	// Data roaming + data enabled flags: try direct IPC first.
	// cpe_daemon's GetMobileConnectionInfo returns a 2896-byte blob;
	// the first two u32s hold datastatus and roamingstatus.
	if ir, err := ipcs.Call(&ipcs.ReqGetMobileConnInfo, 5*time.Second); err == nil && len(ir.Payload) >= 8 {
		ci.DataEnabled        = ir.Payload[0] == 1
		ci.DataRoamingAllowed = ir.Payload[4] == 1
	} else {
		var mc struct {
			Retcode        int `json:"retcode"`
			DataStatus     int `json:"datastatus"`
			RoamingStatus  int `json:"roamingstatus"`
		}
		if err := gaCall("/action/GetMobileConnectionInfo", nil, &mc); err == nil {
			ci.DataEnabled = mc.DataStatus == 1
			ci.DataRoamingAllowed = mc.RoamingStatus == 1
		}
	}
	writeJSON(w, 200, ci)
}

// POST /api/v1/cellular/data-roaming  body: {allowed: true|false}
// Native: direct IPC to cpe_daemon (dstTask=4 msgId=0x9 + 4-byte flag).
// Goahead fallback kept for safety.
func dataRoamingSet(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Allowed bool `json:"allowed"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if _, err := ipcs.Call(ipcs.SetDataRoaming(in.Allowed), 5*time.Second); err == nil {
		writeJSON(w, 200, map[string]any{"source": "ipcs-direct", "allowed": in.Allowed})
		return
	} else { log.Printf("ipcs SetDataRoaming failed: %v", err) }

	status := 0; if in.Allowed { status = 1 }
	var resp map[string]any
	if err := gaCall("/action/SetMobileDataRoamingStatus", map[string]any{"status": status}, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, map[string]any{"source": "goahead-fallback", "allowed": in.Allowed, "stockResp": resp})
}

// --- SMS inbox (native AT+CMGL) ---

func smsInboxHandler(w http.ResponseWriter, r *http.Request) {
	// Text mode first (works on this modem class).
	_, _ = atRun("AT+CMGF=1", 2*time.Second)
	resp, err := atRun(`AT+CMGL="ALL"`, 5*time.Second)
	if err != nil {
		writeErr(w, 502, "AT+CMGL: " + err.Error()); return
	}
	msgs := parseCMGL(resp)
	writeJSON(w, 200, map[string]any{
		"source":   "native-at",
		"smsList":  msgs,
		"total":    len(msgs),
	})
}

type smsMsg struct {
	Index    int    `json:"index"`
	Status   string `json:"status"`
	From     string `json:"from"`
	Date     string `json:"date"`
	Content  string `json:"content"`
}

// parseCMGL extracts +CMGL header lines plus their following content line.
// Each block looks like:
//   +CMGL: 1,"REC UNREAD","+15551234567",,"26/12/09,11:30:00-20"
//   message body here
func parseCMGL(raw string) []smsMsg {
	var out []smsMsg
	lines := strings.Split(raw, "\n")
	for i := 0; i < len(lines); i++ {
		ln := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(ln, "+CMGL:") { continue }
		hdr := strings.TrimPrefix(ln, "+CMGL:")
		fields := splitCSVQuoted(hdr)
		if len(fields) < 1 { continue }
		idx, _ := strconv.Atoi(strings.TrimSpace(fields[0]))
		var m smsMsg
		m.Index = idx
		if len(fields) > 1 { m.Status = strings.Trim(fields[1], ` "`) }
		if len(fields) > 2 { m.From   = strings.Trim(fields[2], ` "`) }
		if len(fields) > 4 { m.Date   = strings.Trim(fields[4], ` "`) }
		if i+1 < len(lines) {
			m.Content = strings.TrimSpace(lines[i+1])
			i++
		}
		out = append(out, m)
	}
	return out
}

// splitCSVQuoted splits an AT-style CSV respecting double-quoted fields.
// e.g. `1,"REC UNREAD","+15551234567",,"26/12/09,11:30"` -> 5 fields.
func splitCSVQuoted(s string) []string {
	var out []string
	var cur strings.Builder
	inQ := false
	for _, c := range s {
		switch {
		case c == '"':
			inQ = !inQ
			cur.WriteRune(c)
		case c == ',' && !inQ:
			out = append(out, cur.String()); cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	if cur.Len() > 0 { out = append(out, cur.String()) }
	return out
}

// --- SMS send (POST {to, text}) native AT+CMGS ---

func smsSendHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct {
		To   string `json:"to"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if in.To == "" || in.Text == "" {
		writeErr(w, 400, "to and text are required"); return
	}
	// Two-stage AT+CMGS: set text mode, issue CMGS with the recipient,
	// then write the body followed by Ctrl-Z (0x1a) terminator.
	_, _ = atRun("AT+CMGF=1", 2*time.Second)
	resp, err := atSendMessage(in.To, in.Text, 10*time.Second)
	if err != nil {
		writeErr(w, 502, "CMGS: " + err.Error()); return
	}
	writeJSON(w, 200, map[string]any{"source": "native-at", "response": resp})
}

// --- USSD dial (native AT+CUSD) ---

func ussdDialHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Code string `json:"code"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if in.Code == "" { writeErr(w, 400, "code required"); return }
	// Enable result reporting, then issue the USSD.
	cmd := `AT+CUSD=1,"` + in.Code + `",15`
	resp, err := atRun(cmd, 15*time.Second)
	if err != nil { writeErr(w, 502, err.Error()); return }
	// Response shape: +CUSD: <m>,"<response>",<dcs>
	content := ""
	if i := strings.Index(resp, "+CUSD:"); i >= 0 {
		rest := resp[i+len("+CUSD:"):]
		if a := strings.IndexByte(rest, '"'); a >= 0 {
			rest = rest[a+1:]
			if b := strings.IndexByte(rest, '"'); b >= 0 {
				content = rest[:b]
			}
		}
	}
	writeJSON(w, 200, map[string]any{"source": "native-at", "response": content, "raw": resp})
}

// --- Soft reboot ---

func systemRebootHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	// Native: fire /sbin/reboot in the background so we can return 202
	// before the kernel actually tears down the webserver.
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = exec.Command("/sbin/reboot").Run()
	}()
	writeJSON(w, 202, map[string]string{"status": "rebooting", "via": "native"})
}

func init() {
	Register("/api/v1/cellular/info",         cellularInfoHandler)
	Register("/api/v1/cellular/data-roaming", dataRoamingSet)
	Register("/api/v1/sms/inbox",             smsInboxHandler)
	Register("/api/v1/sms/send",              smsSendHandler)
	Register("/api/v1/ussd/dial",             ussdDialHandler)
	Register("/api/v1/system/reboot",         systemRebootHandler)
}
