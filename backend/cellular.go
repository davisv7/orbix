// Cellular / SIM / modem endpoints. All currently goahead-backed; migration
// to native QCMAP_CLI or direct QMI is per-endpoint future work.
package main

import (
	"encoding/json"
	"fmt"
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
		b, err := os.ReadFile("/data/hacks/etc/admin-password")
		if err != nil {
			gaErr = err; return
		}
		pw := strings.TrimRight(string(b), "\n")
		// If an admin-username was ever rewritten via /api/v1/admin/username,
		// its plaintext is cached alongside. Falls back to "admin".
		user := "admin"
		if ub, err := os.ReadFile("/data/hacks/etc/admin-username"); err == nil {
			if s := strings.TrimRight(string(ub), "\n"); s != "" { user = s }
		}
		gaClient, gaErr = goahead.New("http://127.0.0.1", user, pw)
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

	// --- Direct IPC calls for all the goahead-equivalents, each
	// backed by a goahead fallback if the IPC path fails. AT-filled
	// fields above take precedence.
	if ir, err := ipcs.Call(&ipcs.ReqGetPinManageStatus, 3*time.Second); err == nil {
		dec := ipcs.DecodePinManageStatus(ir.Payload)
		if v, _ := dec["pinTimes"].(uint32); v > 0 { ci.PinTimes = int(v) }
		if v, _ := dec["pukTimes"].(uint32); v > 0 { ci.PukTimes = int(v) }
	}
	if ir, err := ipcs.Call(&ipcs.ReqGetDialStatus, 3*time.Second); err == nil {
		dec := ipcs.DecodeDialStatus(ir.Payload)
		if v, _ := dec["status"].(uint32); v > 0 { ci.DialStatus = int(v) }
	}
	if ir, err := ipcs.Call(&ipcs.ReqGetInternetMode, 3*time.Second); err == nil {
		dec := ipcs.DecodeInternetMode(ir.Payload)
		if v, _ := dec["mode"].(uint32); v > 0 { ci.InternetMode = int(v) }
	}
	if ir, err := ipcs.Call(&ipcs.ReqGetWirelessNetworkInfo, 3*time.Second); err == nil {
		dec := ipcs.DecodeWirelessNetworkInfo(ir.Payload)
		if v, _ := dec["networkType"].(uint32);       v > 0 { ci.NetworkType   = int(v) }
		if v, _ := dec["volteStatus"].(uint32);       v > 0 { ci.VolteStatus   = int(v) }
		if v, _ := dec["networkDetailType"].(uint32); v > 0 { ci.NetworkDetail = int(v) }
	}
	// Data roaming + data enabled flags: direct IPC.
	if ir, err := ipcs.Call(&ipcs.ReqGetMobileConnInfo, 5*time.Second); err == nil {
		dec := ipcs.DecodeMobileConnectionInfo(ir.Payload)
		if v, ok := dec["datastatus"].(uint32); ok    { ci.DataEnabled        = v == 1 }
		if v, ok := dec["roamingstatus"].(uint32); ok { ci.DataRoamingAllowed = v == 1 }
	} else {
		log.Printf("ipcs GetMobileConnectionInfo failed: %v", err)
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

// --- SMS inbox (native AT+CMGL / AT+CMGD) ---

// GET  /api/v1/sms/inbox             -> AT+CMGL "ALL"  (list every message incl. status reports)
// DELETE /api/v1/sms/inbox {index:N} -> AT+CMGD=N      (delete one)
// DELETE /api/v1/sms/inbox {delflag:"read"|"readsent"|"all"} -> AT+CMGD=0,<n>  (bulk delete)
func smsInboxHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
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
	case "DELETE":
		var in struct {
			Index   int    `json:"index"`
			Delflag string `json:"delflag"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, 400, err.Error()); return
		}
		var cmd string
		switch in.Delflag {
		case "":
			if in.Index <= 0 { writeErr(w, 400, "index or delflag required"); return }
			cmd = fmt.Sprintf("AT+CMGD=%d", in.Index)
		case "read":     cmd = "AT+CMGD=0,1"
		case "readsent": cmd = "AT+CMGD=0,2"
		case "readsentunsent": cmd = "AT+CMGD=0,3"
		case "all":      cmd = "AT+CMGD=0,4"
		default:
			writeErr(w, 400, "delflag must be read|readsent|readsentunsent|all"); return
		}
		resp, err := atRun(cmd, 5*time.Second)
		if err != nil { writeErr(w, 502, "AT+CMGD: "+err.Error()); return }
		writeJSON(w, 200, map[string]any{"source": "native-at", "cmd": cmd, "response": resp})
	default:
		writeErr(w, 405, "method not allowed")
	}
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

// --- SMS send (POST {to, text, deliveryReport?}) native AT+CMGS ---

func smsSendHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct {
		To             string `json:"to"`
		Text           string `json:"text"`
		DeliveryReport bool   `json:"deliveryReport"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if in.To == "" || in.Text == "" {
		writeErr(w, 400, "to and text are required"); return
	}
	_, _ = atRun("AT+CMGF=1", 2*time.Second)
	// AT+CSMP <fo> byte bit 5 = SRR (status report request). With bit 5 set,
	// <fo>=0x11=17 (default MTI=01 + SRR bit); cleared, <fo>=0x01=1.
	// Validity period byte 167 ~= 24h, PID=0, DCS=0 (GSM 7-bit).
	// AT+CSMP <fo> byte: MTI=01 (bits 0-1), VPF=10 relative (bits 3-4 = 0x10),
	// SRR status-report-request (bit 5 = 0x20). vp=167 is ~24h. So <fo>=0x11=17
	// is the default (no SRR); <fo>=0x31=49 adds SRR. <fo>=1 without a VPF
	// is inconsistent with vp=167 and the modem rejects it with ERROR.
	fo := 17; if in.DeliveryReport { fo = 49 }
	_, _ = atRun(fmt.Sprintf("AT+CSMP=%d,167,0,0", fo), 2*time.Second)
	resp, err := atSendMessage(in.To, in.Text, 10*time.Second)
	if err != nil {
		writeErr(w, 502, "CMGS: " + err.Error()); return
	}
	writeJSON(w, 200, map[string]any{"source": "native-at", "response": resp, "deliveryReport": in.DeliveryReport})
}

// --- SMS status reports toggle (POST {enabled}) ---
// AT+CNMI=<mode>,<mt>,<bm>,<ds>,<bfr>. ds=1 routes SMS-STATUS-REPORT
// indications to TE; ds=2 stores them in the reader side's memory.
// We prefer ds=2 so AT+CMGL "ALL" surfaces them next GET /inbox.
// AT+CSMP flips the SRR bit on the next AT+CMGS; set here so the
// behavior persists across orbix-api restarts (modem keeps it).
func smsStatusReportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Enabled bool `json:"enabled"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	// See smsSendHandler for the <fo> encoding. Default (no SRR) is 17;
	// SRR-on is 49. Also ds=2 routes delivery reports into the message
	// store so GET /inbox surfaces them via AT+CMGL "ALL".
	ds, fo := 0, 17
	if in.Enabled { ds, fo = 2, 49 }
	cnmi := fmt.Sprintf("AT+CNMI=1,1,0,%d,0", ds)
	csmp := fmt.Sprintf("AT+CSMP=%d,167,0,0", fo)
	r1, err := atRun(cnmi, 3*time.Second)
	if err != nil { writeErr(w, 502, "CNMI: "+err.Error()); return }
	r2, err := atRun(csmp, 3*time.Second)
	if err != nil { writeErr(w, 502, "CSMP: "+err.Error()); return }
	writeJSON(w, 200, map[string]any{
		"source": "native-at", "enabled": in.Enabled,
		"cnmi": cnmi, "csmp": csmp, "cnmiResp": r1, "csmpResp": r2,
	})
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

// --- Manual cell-network selection (native AT+COPS) ---
//
// AT+COPS? returns the current mode + optionally the current operator.
// AT+COPS=? scans every reachable network -- slow (30-60s typical).
// AT+COPS=<mode>[,<format>[,<oper>[,<AcT>]]] registers:
//   mode: 0=auto, 1=manual, 2=deregister, 4=manual-fallback-to-auto
//   format: 0=long alpha, 1=short alpha, 2=numeric
//   oper: operator identifier in the chosen format (numeric is "MCCMNC")
//   AcT: 0=GSM, 2=UTRAN, 7=E-UTRAN (LTE), 13=E-UTRAN NR5G
//
// Access technology (<act>) in response tuples uses the same enum.

type netOperator struct {
	Stat       int    `json:"stat"`    // 0=unknown, 1=available, 2=current, 3=forbidden
	LongName   string `json:"longName"`
	ShortName  string `json:"shortName"`
	Numeric    string `json:"numeric"` // MCCMNC
	AccessTech int    `json:"accessTech"`
}

// parseCOPSList extracts tuples from an +COPS: response.
// Line shape: +COPS: (2,"AT&T","AT&T","310410",7),(1,"T-Mobile",...),,(0-4),(0-2)
func parseCOPSList(raw string) []netOperator {
	var out []netOperator
	i := strings.Index(raw, "+COPS:")
	if i < 0 { return out }
	body := raw[i+len("+COPS:"):]
	for {
		open := strings.IndexByte(body, '(')
		if open < 0 { break }
		close := strings.IndexByte(body[open:], ')')
		if close < 0 { break }
		tuple := body[open+1 : open+close]
		body = body[open+close+1:]
		// Operator tuples quote the long + short names; the trailing
		// mode-list and act-list tuples are bare ints like "(0,1,2,4)"
		// or ranges "(0-4)" and don't contain quotes. Filter on that.
		if !strings.Contains(tuple, `"`) { continue }
		fields := splitCSVQuoted(tuple)
		if len(fields) < 4 { continue }
		stat, _ := strconv.Atoi(strings.TrimSpace(fields[0]))
		var op netOperator
		op.Stat = stat
		op.LongName  = strings.Trim(fields[1], ` "`)
		op.ShortName = strings.Trim(fields[2], ` "`)
		op.Numeric   = strings.Trim(fields[3], ` "`)
		if len(fields) > 4 { op.AccessTech, _ = strconv.Atoi(strings.TrimSpace(fields[4])) }
		out = append(out, op)
	}
	return out
}

// POST /api/v1/cellular/network-scan
// AT+COPS=? -- slow; timeout 90s.
func networkScanHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	raw, err := atRun("AT+COPS=?", 90*time.Second)
	if err != nil { writeErr(w, 502, "COPS=?: "+err.Error()); return }
	ops := parseCOPSList(raw)
	writeJSON(w, 200, map[string]any{
		"source":    "native-at",
		"operators": ops,
		"count":     len(ops),
	})
}

// POST /api/v1/cellular/network-register
// Body: {mode: "auto"|"manual"|"deregister"|"manual-auto",
//        numeric?: "MCCMNC", accessTech?: int}
//
// For manual modes, numeric is required. accessTech is optional
// (default omitted -> let modem choose).
func networkRegisterHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct {
		Mode       string `json:"mode"`
		Numeric    string `json:"numeric"`
		AccessTech *int   `json:"accessTech"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	var modeN int
	switch in.Mode {
	case "auto":        modeN = 0
	case "manual":      modeN = 1
	case "deregister":  modeN = 2
	case "manual-auto": modeN = 4
	default: writeErr(w, 400, "mode must be auto|manual|deregister|manual-auto"); return
	}
	var cmd string
	switch modeN {
	case 0, 2:
		cmd = fmt.Sprintf("AT+COPS=%d", modeN)
	default:
		if in.Numeric == "" { writeErr(w, 400, "numeric MCCMNC required for manual modes"); return }
		if in.AccessTech != nil {
			cmd = fmt.Sprintf(`AT+COPS=%d,2,"%s",%d`, modeN, in.Numeric, *in.AccessTech)
		} else {
			cmd = fmt.Sprintf(`AT+COPS=%d,2,"%s"`, modeN, in.Numeric)
		}
	}
	resp, err := atRun(cmd, 60*time.Second)
	if err != nil { writeErr(w, 502, "COPS set: "+err.Error()); return }
	writeJSON(w, 200, map[string]any{
		"source":   "native-at",
		"cmd":      cmd,
		"response": resp,
	})
}

// GET /api/v1/cellular/network-status
// AT+COPS? -> {mode, format, operator?, accessTech?}
func networkStatusHandler(w http.ResponseWriter, r *http.Request) {
	raw, err := atRun("AT+COPS?", 5*time.Second)
	if err != nil { writeErr(w, 502, err.Error()); return }
	out := map[string]any{"source": "native-at", "raw": raw}
	// +COPS: <mode>[,<format>,"<oper>"[,<act>]]
	i := strings.Index(raw, "+COPS:")
	if i >= 0 {
		rest := strings.TrimSpace(raw[i+len("+COPS:"):])
		fields := splitCSVQuoted(rest)
		if len(fields) > 0 { out["mode"], _ = strconv.Atoi(strings.TrimSpace(fields[0])) }
		if len(fields) > 1 { out["format"], _ = strconv.Atoi(strings.TrimSpace(fields[1])) }
		if len(fields) > 2 { out["operator"] = strings.Trim(fields[2], ` "`) }
		if len(fields) > 3 { out["accessTech"], _ = strconv.Atoi(strings.TrimSpace(fields[3])) }
	}
	writeJSON(w, 200, out)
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
	Register("/api/v1/sms/status-report",     smsStatusReportHandler)
	Register("/api/v1/cellular/network-scan",     networkScanHandler)
	Register("/api/v1/cellular/network-register", networkRegisterHandler)
	Register("/api/v1/cellular/network-status",   networkStatusHandler)
	Register("/api/v1/ussd/dial",             ussdDialHandler)
	Register("/api/v1/system/reboot",         systemRebootHandler)
}
