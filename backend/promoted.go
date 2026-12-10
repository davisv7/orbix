// Promoted endpoints: named orbix /api/v1/* paths that are clean wrappers
// over specific goahead calls. Each one has a proper request/response
// shape documented in its doc comment -- that's how the external API
// stabilizes while the internals still call goahead.
package main

import (
	"fmt"
	"bufio"
	"encoding/json"
	"encoding/xml"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/davisv7/orbix/backend/ipcs"
)

// GET /api/v1/firewall  -- current firewall config.
// Native: reads /data/mobileap_firewall.xml directly. Falls back to
// goahead if the XML is missing or unparseable.
func firewallGet(w http.ResponseWriter, r *http.Request) {
	if cfg, err := readFirewallXML("/data/mobileap_firewall.xml"); err == nil {
		writeJSON(w, 200, map[string]any{
			"source":              "native-xml",
			"firewallEnabled":     cfg.FirewallEnabled,
			"firewallPktsAllowed": cfg.FirewallPktsAllowed,
			"upnpInboundPinhole":  cfg.UPNPInboundPinhole,
		})
		return
	}
	var resp any
	if err := gaCall("/action/GetFirewallCfg", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

type firewallXML struct {
	XMLName             xml.Name `xml:"system"`
	FirewallEnabled     int      `xml:"MobileAPFirewallCfg>FirewallEnabled"`
	FirewallPktsAllowed int      `xml:"MobileAPFirewallCfg>FirewallPktsAllowed"`
	UPNPInboundPinhole  int      `xml:"MobileAPFirewallCfg>UPNPInboundPinhole"`
}

func readFirewallXML(path string) (*firewallXML, error) {
	b, err := os.ReadFile(path)
	if err != nil { return nil, err }
	var fw firewallXML
	if err := xml.Unmarshal(b, &fw); err != nil { return nil, err }
	return &fw, nil
}

// GET /api/v1/firewall/portforward -- port forwarding rules.
// Native: parses `iptables -t nat -S PREROUTING_PORTFORWARDING` on the
// device, where QCMAP installs each port forward as a DNAT rule. Falls
// back to goahead if iptables isn't readable or we don't recognize
// the rule shape.
func portForwardGet(w http.ResponseWriter, r *http.Request) {
	if rules, err := readPortForwardRules(); err == nil {
		writeJSON(w, 200, map[string]any{
			"source":          "native-iptables",
			"portForwardList": rules,
		})
		return
	}
	var resp any
	if err := gaCall("/action/GetPortForwardCfg", nil, &resp); err != nil {
		for _, p := range []string{"/action/GetPortFwdCfg", "/action/GetPortForwardingCfg", "/action/GetPortMapCfg"} {
			if err2 := gaCall(p, nil, &resp); err2 == nil { writeJSON(w, 200, resp); return }
		}
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

type portForwardRule struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	WanPort  string `json:"wanport"`
	LanIP    string `json:"lanip"`
	LanPort  string `json:"lanport"`
	Status   int    `json:"status"`
}

// readPortForwardRules shells out to iptables and parses DNAT entries.
// Each stock port-forward rule looks like:
//
//   -A PREROUTING_PORTFORWARDING ! -i bridge0 -p tcp -m tcp --dport 8080 \
//      -j DNAT --to-destination 192.168.1.10:80
func readPortForwardRules() ([]portForwardRule, error) {
	out, err := exec.Command("iptables", "-t", "nat", "-S", "PREROUTING_PORTFORWARDING").Output()
	if err != nil { return nil, err }
	var rules []portForwardRule
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "-A ") || !strings.Contains(line, "-j DNAT") {
			continue
		}
		fields := strings.Fields(line)
		var r portForwardRule
		r.Status = 1
		for i := 0; i < len(fields); i++ {
			switch fields[i] {
			case "-p":
				if i+1 < len(fields) { r.Protocol = fields[i+1] }
			case "--dport":
				if i+1 < len(fields) { r.WanPort = fields[i+1] }
			case "--to-destination":
				if i+1 < len(fields) {
					dst := fields[i+1]
					if j := strings.LastIndex(dst, ":"); j >= 0 {
						r.LanIP = dst[:j]; r.LanPort = dst[j+1:]
					} else {
						r.LanIP = dst
					}
				}
			case "-m":
				// skip module arg
				i++
			}
		}
		// QCMAP doesn't embed a human name in the iptables rule; expose the
		// rule number as a placeholder so the UI table has something unique.
		r.Name = fmt.Sprintf("rule-%d", len(rules)+1)
		rules = append(rules, r)
	}
	// An empty chain is a valid result -- caller should not fall back.
	if rules == nil { rules = []portForwardRule{} }
	return rules, nil
}

// /api/v1/apn/profiles -- APN profile list + CRUD.
// Native: talks directly to cpe_daemon over /tmp/MY_SOCKET using the
// wire format RE'd via LD_PRELOAD (see qcmap-bridge/captures/).
//
// Methods:
//   GET    -- list profiles (DecodeProfileList)
//   POST   -- add new profile (Index ignored, server allocates)
//   PUT    -- modify existing profile (Index required)
//   DELETE -- delete profile (Index required, other fields ignored)
//
// Response for Add/Set/Delete is a 44-byte task header with no payload;
// treat a successful round-trip as success.
func apnProfilesHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		if ir, err := ipcs.Call(&ipcs.ReqGetProfile, 5*time.Second); err == nil {
			writeJSON(w, 200, ipcs.DecodeProfileList(ir.Payload))
			return
		} else { log.Printf("ipcs GetProfile failed: %v", err) }
		var resp any
		if err := gaCall("/action/GetProfile", nil, &resp); err != nil {
			writeErr(w, 502, err.Error()); return
		}
		writeJSON(w, 200, resp)
	case "POST", "PUT":
		var in struct {
			Index       uint32 `json:"index"`
			ProfileName string `json:"profilename"`
			Username    string `json:"username"`
			Password    string `json:"password"`
			APN         string `json:"apn"`
			AuthMode    uint32 `json:"authmode"`
			IPType      uint32 `json:"iptype"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, 400, err.Error()); return
		}
		if r.Method == "PUT" && in.Index == 0 {
			writeErr(w, 400, "PUT requires index"); return
		}
		p := ipcs.APNProfile{
			Index: in.Index, ProfileName: in.ProfileName,
			Username: in.Username, Password: in.Password,
			APN: in.APN, AuthMode: in.AuthMode, IPType: in.IPType,
		}
		var req *ipcs.Request
		if r.Method == "POST" {
			req = ipcs.AddProfile(p)
		} else {
			req = ipcs.SetProfile(p)
		}
		if _, err := ipcs.Call(req, 5*time.Second); err != nil {
			writeErr(w, 502, err.Error()); return
		}
		writeJSON(w, 200, map[string]any{"source": "ipcs-direct", "method": r.Method})
	case "DELETE":
		var in struct{ Index uint32 `json:"index"` }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, 400, err.Error()); return
		}
		if in.Index == 0 { writeErr(w, 400, "index required"); return }
		if _, err := ipcs.Call(ipcs.DeleteProfile(in.Index), 5*time.Second); err != nil {
			writeErr(w, 502, err.Error()); return
		}
		writeJSON(w, 200, map[string]any{"source": "ipcs-direct", "deleted": in.Index})
	default:
		writeErr(w, 405, "method not allowed")
	}
}

// extractApnProfiles scrapes printable-ASCII runs out of the IPCS
// response for the "GetProfile" call. The response is a C struct
// array we haven't fully decoded yet; profiles are at fixed offsets
// but the layout changes per firmware. For now, return the big
// substrings so the UI has something to show.
func extractApnProfiles(b []byte) []map[string]string {
	var out []map[string]string
	var cur []byte
	strs := []string{}
	for _, c := range b {
		if c >= 32 && c < 127 {
			cur = append(cur, c)
		} else {
			if len(cur) >= 4 { strs = append(strs, string(cur)) }
			cur = cur[:0]
		}
	}
	if len(cur) >= 4 { strs = append(strs, string(cur)) }
	// Rough pairing: look for uppercase APN-like strings and the
	// profile name they precede/follow.
	for i, s := range strs {
		if (len(s) > 4 && strings.ContainsRune(s, '.')) || strings.HasPrefix(s, "EAAA") {
			p := map[string]string{"apn": s}
			if i > 0 && len(strs[i-1]) > 2 { p["profileName"] = strs[i-1] }
			out = append(out, p)
		}
	}
	return out
}

// POST /api/v1/wifi/station/scan -- scan nearby Wi-Fi networks.
// Native: direct IPC to cpe_daemon; goahead fallback for safety.
func wifiStationScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	if ir, err := ipcs.Call(&ipcs.ReqWifiStationScan, 10*time.Second); err == nil {
		dec := ipcs.DecodeWifiStationScan(ir.Payload)
		dec["source"] = "ipcs-direct"
		dec["rawHex"] = fmt.Sprintf("%x", ir.Payload)
		dec["strings"] = extractAsciiRuns(ir.Payload, 4)
		writeJSON(w, 200, dec)
		return
	} else { log.Printf("ipcs WifiStationScan failed: %v", err) }
	var resp any
	if err := gaCall("/action/WifiStationScan", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// GET /api/v1/wifi/station/info -- current Wi-Fi client (station) status.
func wifiStationInfo(w http.ResponseWriter, r *http.Request) {
	if ir, err := ipcs.Call(&ipcs.ReqGetWifiStationInfo, 5*time.Second); err == nil {
		dec := ipcs.DecodeWifiStationInfo(ir.Payload)
		dec["source"] = "ipcs-direct"
		dec["rawHex"] = fmt.Sprintf("%x", ir.Payload)
		dec["strings"] = extractAsciiRuns(ir.Payload, 4)
		writeJSON(w, 200, dec)
		return
	} else { log.Printf("ipcs GetWifiStationInfo failed: %v", err) }
	var resp any
	if err := gaCall("/action/GetWifiStationInfo", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// extractAsciiRuns pulls printable-ASCII strings of >= minLen out of
// a binary blob -- a quick way to surface human-readable fields from
// an IPC response we haven't fully decoded yet.
func extractAsciiRuns(b []byte, minLen int) []string {
	var out []string
	var cur []byte
	for _, c := range b {
		if c >= 32 && c < 127 {
			cur = append(cur, c)
		} else {
			if len(cur) >= minLen { out = append(out, string(cur)) }
			cur = cur[:0]
		}
	}
	if len(cur) >= minLen { out = append(out, string(cur)) }
	return out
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

// POST /api/v1/wifi/ssids/set -- edit any of the 4 SSIDs.
// Body: {wifiList: [{slot, ssid, status, securitykey (plaintext), securitymode,
//                    broadcast, mode, bandwidth, channel, maxuser, ...}, ...]}
// We re-encode each plaintext securitykey via the goahead client's
// password_encode (same crypto as the login), and build the full form-order
// payload /action/SetWirelessInfo expects (field names in the stock UI's
// serializeArray order plus the renamed duplicates it then adds).
func wifiSetSSIDs(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct {
		WifiList []map[string]any `json:"wifiList"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}

	intOr := func(e map[string]any, k string, d int) int {
		if v, ok := e[k]; ok {
			switch x := v.(type) {
			case float64: return int(x)
			case int:     return x
			case string:  var n int; fmt.Sscanf(x, "%d", &n); return n
			}
		}
		return d
	}
	strOr := func(e map[string]any, k, d string) string {
		if v, ok := e[k].(string); ok { return v }
		return d
	}
	// Native SET via direct cpe_daemon IPC. Payload and task header
	// shaped by byte-diff against captured goahead write; slot 0 and
	// slot 1 have asymmetric field offsets (see ipcs.SetWirelessInfo).
	var slots [2]ipcs.WifiSSID
	for i, e := range in.WifiList {
		if i > 1 { break }
		slots[i] = ipcs.WifiSSID{
			SSID:         strOr(e, "ssid", ""),
			SecurityKey:  strOr(e, "securitykey", ""),
			SecurityMode: uint32(intOr(e, "securitymode", 3)),
			Mode:         uint32(intOr(e, "mode", 4+i)),
			Broadcast:    uint32(intOr(e, "broadcast", 1)),
			Sleeptime:    uint32(intOr(e, "sleeptime", 10)),
			MaxUser:      uint32(intOr(e, "maxuser", 10)),
		}
	}
	if _, err := ipcs.Call(ipcs.SetWirelessInfo(slots), 8*time.Second); err == nil {
		writeJSON(w, 200, map[string]any{"source": "ipcs-direct", "retcode": 0})
		return
	} else { log.Printf("ipcs SetWirelessInfo failed: %v", err) }

	// goahead fallback preserved for safety
	g, err := getGoahead()
	if err != nil { writeErr(w, 500, err.Error()); return }
	if err := g.RefreshPriKey(); err != nil {
		writeErr(w, 502, "refresh priKey: " + err.Error()); return
	}

	// Build the wire-format wifiList in the exact shape the stock UI sends.
	payload := map[string]any{"wifiList": []map[string]any{}}
	for _, e := range in.WifiList {
		plaintextKey := strOr(e, "securitykey", "")
		encKey, err := g.EncodePassword(plaintextKey)
		if err != nil { writeErr(w, 502, "encode key: " + err.Error()); return }
		row := map[string]any{
			"freqband":     intOr(e, "freqband", 0),
			"status":       fmt.Sprintf("%d", intOr(e, "status", intOr(e, "ssidstatus", 1))),
			"ssid":         strOr(e, "ssid", ""),
			"securitymode": intOr(e, "securitymode", 3),
			"securitykey":  encKey,
			"mode":         intOr(e, "mode", 4),
			"channel":      intOr(e, "channel", 0),
			"bandwidth":    intOr(e, "bandwidth", 0),
			"broadcast":    intOr(e, "broadcast", 1),
			"sleeptime":    intOr(e, "sleeptime", 10),
			"wmm":          fmt.Sprintf("%d", intOr(e, "wmm", intOr(e, "wmmenable", 0))),
			"userprivacy":  fmt.Sprintf("%d", intOr(e, "userprivacy", intOr(e, "apisolate", 0))),
			"maxuser":      intOr(e, "maxuser", 10),
			"band":         intOr(e, "band", intOr(e, "freqband", 0)),
			"wmmenable":    intOr(e, "wmm", intOr(e, "wmmenable", 0)),
			"apisolate":    intOr(e, "userprivacy", intOr(e, "apisolate", 0)),
		}
		payload["wifiList"] = append(payload["wifiList"].([]map[string]any), row)
	}
	var resp any
	if err := gaCall("/action/SetWirelessInfo", payload, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

// Sort helper for stable JSON output (unused for now, retained for later).
var _ = sort.Strings
var _ = strings.Contains

// GET /api/v1/wifi/ssids/full -- GetWirelessInfo + decode securitykey plaintext
// so the edit UI can show + modify current passwords inline.
//
// Native path: direct IPC to cpe_daemon. Response is 304 bytes of
// binary that we scrape SSIDs out of; goahead fallback stays for the
// decoded-password field because the direct response uses a different
// (unencoded) format than the goahead JSON.
func wifiSSIDsFull(w http.ResponseWriter, r *http.Request) {
	if ir, err := ipcs.Call(&ipcs.ReqGetWirelessInfo, 5*time.Second); err == nil {
		writeJSON(w, 200, ipcs.DecodeWirelessInfo(ir.Payload))
		return
	} else { log.Printf("ipcs GetWirelessInfo failed: %v", err) }
	g, err := getGoahead()
	if err != nil { writeErr(w, 500, err.Error()); return }
	if err := g.RefreshPriKey(); err != nil {
		writeErr(w, 502, "refresh priKey: " + err.Error()); return
	}
	var resp struct {
		Retcode  int                      `json:"retcode"`
		WifiList []map[string]any         `json:"wifiList"`
	}
	if err := g.Call("/action/GetWirelessInfo", nil, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	for i := range resp.WifiList {
		enc, ok := resp.WifiList[i]["securitykey"].(string)
		if !ok || enc == "" { continue }
		if p, derr := g.DecodePassword(enc); derr == nil {
			resp.WifiList[i]["securitykey"] = p
		}
	}
	writeJSON(w, 200, map[string]any{
		"retcode":  resp.Retcode,
		"wifiList": resp.WifiList,
	})
}

func init() {
	Register("/api/v1/firewall",              firewallGet)
	Register("/api/v1/firewall/portforward",  portForwardGet)
	Register("/api/v1/apn/profiles",          apnProfilesHandler)
	Register("/api/v1/wifi/station/scan",     wifiStationScan)
	Register("/api/v1/wifi/station/info",     wifiStationInfo)
	Register("/api/v1/system/logs",           logsHandler)
	Register("/api/v1/wifi/ssids/set",        wifiSetSSIDs)
	Register("/api/v1/wifi/ssids/full",       wifiSSIDsFull)
}
