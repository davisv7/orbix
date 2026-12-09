// Cellular / SIM / modem endpoints. All currently goahead-backed; migration
// to native QCMAP_CLI or direct QMI is per-endpoint future work.
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"github.com/davisv7/orbix/backend/goahead"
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
	var pin struct {
		Retcode   int `json:"retcode"`
		SimStatus int `json:"simStatus"`
		PinStatus int `json:"pinStatus"`
		PinTimes  int `json:"pinTimes"`
		PukTimes  int `json:"pukTimes"`
	}
	if err := gaCall("/goform/GetPinManageStatus", nil, &pin); err == nil {
		ci.SimStatus = pin.SimStatus; ci.PinStatus = pin.PinStatus
		ci.PinTimes = pin.PinTimes; ci.PukTimes = pin.PukTimes
	}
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
		ci.OperatorName = wn.OperatorName
		ci.NetworkType = wn.NetworkType
		ci.SignalLevel = wn.SigLevel
		ci.RoamStatus = wn.RoamStatus
		ci.VolteStatus = wn.VolteStatus
		ci.NetworkDetail = wn.NetworkDetailType
	}
	// Data roaming allowed-state (distinct from "currently roaming")
	var mc struct {
		Retcode        int `json:"retcode"`
		DataStatus     int `json:"datastatus"`
		RoamingStatus  int `json:"roamingstatus"`
	}
	if err := gaCall("/action/GetMobileConnectionInfo", nil, &mc); err == nil {
		ci.DataEnabled = mc.DataStatus == 1
		ci.DataRoamingAllowed = mc.RoamingStatus == 1
	}
	writeJSON(w, 200, ci)
}

// POST /api/v1/cellular/data-roaming  body: {allowed: true|false}
// Internals: /action/SetMobileDataRoamingStatus (goahead-backed).
func dataRoamingSet(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Allowed bool `json:"allowed"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	status := 0
	if in.Allowed { status = 1 }
	var resp map[string]any
	if err := gaCall("/action/SetMobileDataRoamingStatus", map[string]any{"status": status}, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, map[string]any{"allowed": in.Allowed, "stockResp": resp})
}

// --- SMS inbox ---

func smsInboxHandler(w http.ResponseWriter, r *http.Request) {
	var box map[string]any
	if err := gaCall("/action/GetSmsBoxInfo", nil, &box); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	writeJSON(w, 200, box)
}

// --- SMS send (POST {to, text}) ---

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
	// SendSmsMessage shape (per stock JS): {sms: {phoneNumber, content}}
	req := map[string]any{
		"sms": map[string]any{"phoneNumber": in.To, "content": in.Text},
	}
	var resp map[string]any
	if err := gaCall("/action/SendSmsMessage", req, &resp); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// --- USSD dial ---

func ussdDialHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Code string `json:"code"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if in.Code == "" { writeErr(w, 400, "code required"); return }
	var resp map[string]any
	if err := gaCall("/action/UssdOrigReq", map[string]any{"code": in.Code}, &resp); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	writeJSON(w, 200, resp)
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
