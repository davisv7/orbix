// orbix-api: tiny HTTP server for the RC400L admin.
//
// Endpoints:
//   GET  /api/v1/health          -- liveness, uptime, go runtime version
//   GET  /api/v1/device/info     -- model, firmware, kernel, hostname
//   GET  /api/v1/device/stats    -- uptime, loadavg, memory, battery (live)
//   GET  /api/v1/wifi/ssids      -- real SSID list from XML config files
//   GET  /api/v1/adblock         -- current adblock hosts file (lines)
//   POST /api/v1/adblock         -- replace adblock hosts file + SIGHUP dnsmasq
//
// All non-API paths serve from --root (default /opt/orbix/web).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	version   = "0.1.0"
	started   = time.Now()
	adblockFile = "/data/hacks/etc/adblock-hosts"
	wlan24File  = "/etc/xml/wlan/wlan_conf_8192.xml"
	wlan5File   = "/etc/xml/wlan/wlan_conf_6174.xml"
	dnsmasqPidFile = "/data/dnsmasq.pid"
)

/* ---------- helpers ---------- */

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
func readFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
func parseMeminfo() map[string]int64 {
	out := map[string]int64{}
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		v, _ := strconv.ParseInt(fields[1], 10, 64)
		out[key] = v // kB
	}
	return out
}
func parseBattery() (level int, voltMV int, tempC int, ok bool) {
	// Scan the last few dmesg-visible odm_notify lines (kernel log file).
	// Device emits: "###M### odm_notify: volt_avg=4213 bat_level=5 bat_temperature=23"
	// We tail /proc/kmsg via a short read, or just look at the ring via dmesg.
	cmd := exec.Command("dmesg")
	out, err := cmd.Output()
	if err != nil {
		return
	}
	lines := strings.Split(string(out), "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-200; i-- {
		if !strings.Contains(lines[i], "odm_notify:") {
			continue
		}
		// extract three fields
		for _, kv := range strings.Fields(lines[i]) {
			parts := strings.SplitN(kv, "=", 2)
			if len(parts) != 2 {
				continue
			}
			v, err := strconv.Atoi(parts[1])
			if err != nil {
				continue
			}
			switch parts[0] {
			case "bat_level":
				level = v
			case "volt_avg":
				voltMV = v
			case "bat_temperature":
				tempC = v
			}
		}
		ok = true
		return
	}
	return
}

/* ---------- handlers ---------- */

func health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"status":  "ok",
		"version": version,
		"uptime":  time.Since(started).Round(time.Second).String(),
		"go":      runtime.Version(),
	})
}

func deviceInfo(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	kv, _ := readFile("/proc/version")
	writeJSON(w, 200, map[string]any{
		"model":      "Orbic Speed RC400L",
		"firmware":   "ORB400L_V1.2.0_BVZRT (orbix-" + version + ")",
		"hardware":   "MDM9207 ARMv7 / 160MB RAM",
		"hostname":   host,
		"kernel":     firstLine(kv),
		"serialAbbr": "6d4efff",
	})
}

func deviceStats(w http.ResponseWriter, r *http.Request) {
	up, _ := readFile("/proc/uptime")
	loadavg, _ := readFile("/proc/loadavg")
	mem := parseMeminfo()
	batLevel, batVolt, batTemp, batOk := parseBattery()
	resp := map[string]any{
		"uptimeSec":    0.0,
		"loadavg":      strings.Fields(strings.TrimSpace(loadavg))[:3],
		"memTotalKB":   mem["MemTotal"],
		"memFreeKB":    mem["MemFree"],
		"memAvailKB":   mem["MemAvailable"],
		"memCachedKB":  mem["Cached"],
	}
	if upFields := strings.Fields(strings.TrimSpace(up)); len(upFields) >= 1 {
		resp["uptimeSec"], _ = strconv.ParseFloat(upFields[0], 64)
	}
	if batOk {
		resp["battery"] = map[string]any{
			"levelPct": batLevel * 10,
			"voltMV":   batVolt,
			"tempC":    batTemp,
		}
	}
	writeJSON(w, 200, resp)
}

/* ---------- WiFi SSIDs from live hostapd configs ---------- */

// read key=value lines from a file (hostapd-format)
func readKV(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	kv := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			kv[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return kv, nil
}

// decode wpa/wpa_pairwise into our security label
func securityLabel(kv map[string]string) string {
	wpa := kv["wpa"]
	wp := kv["wpa_pairwise"] + "+" + kv["rsn_pairwise"]
	switch wpa {
	case "0":
		return "Open"
	case "1":
		return "WPA"
	case "2":
		if strings.Contains(wp, "TKIP") {
			return "WPA/WPA2 Mixed"
		}
		return "WPA2-AES"
	case "3":
		return "WPA/WPA2 Mixed"
	}
	return "Unknown"
}

func wifiSSIDs(w http.ResponseWriter, r *http.Request) {
	result := []map[string]any{}
	slots := []struct {
		slot int
		name string
		live string // /tmp live hostapd conf (empty if slot is latent)
	}{
		{0, "primary-2.4GHz", "/tmp/hostapd_wlan0.conf"},
		{1, "primary-5GHz",   "/tmp/hostapd_wlan1.conf"},
		{2, "guest-1",        "/tmp/hostapd_wlan2.conf"},
		{3, "guest-2",        "/tmp/hostapd_wlan3.conf"},
	}
	for _, s := range slots {
		entry := map[string]any{
			"slot":     s.slot,
			"name":     s.name,
			"enabled":  false,
			"ssid":     "",
			"security": "Open",
			"source":   "latent (no live hostapd)",
		}
		if kv, err := readKV(s.live); err == nil && kv["ssid"] != "" {
			entry["enabled"] = true
			entry["ssid"] = kv["ssid"]
			entry["security"] = securityLabel(kv)
			entry["broadcast"] = kv["ignore_broadcast_ssid"] != "1"
			entry["source"] = s.live
		}
		result = append(result, entry)
	}
	writeJSON(w, 200, result)
}

/* ---------- adblock hosts CRUD ---------- */

func adblockGet(w http.ResponseWriter, r *http.Request) {
	s, err := readFile(adblockFile)
	if err != nil && !os.IsNotExist(err) {
		writeErr(w, 500, err.Error())
		return
	}
	// Split into (comment-preserving) lines
	lines := []string{}
	count := 0
	for _, l := range strings.Split(s, "\n") {
		lines = append(lines, l)
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") {
			count++
		}
	}
	// drop trailing empty from split
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	writeJSON(w, 200, map[string]any{
		"path":         adblockFile,
		"activeCount":  count,
		"lines":        lines,
		"text":         s,
	})
}

func adblockPut(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20)) // 1MB cap
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var in struct{ Text string `json:"text"` }
	if err := json.Unmarshal(body, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Normalize: ensure trailing newline
	if !strings.HasSuffix(in.Text, "\n") {
		in.Text += "\n"
	}
	tmp := adblockFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(in.Text), 0644); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := os.Rename(tmp, adblockFile); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// SIGHUP dnsmasq to reload
	pidBytes, err := os.ReadFile(dnsmasqPidFile)
	if err == nil {
		pid, _ := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
		if pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGHUP)
		}
	}
	adblockGet(w, r)
}


/* ---------- config backup / restore ---------- */

type backupV2 struct {
	Format    string            `json:"format"`
	Version   string            `json:"version"`
	CreatedAt string            `json:"createdAt"`
	Device    map[string]any    `json:"device"`
	// Each section is a map[string]any of the file's parsed JSON (or a raw
	// text blob for the adblock hosts file). Omitted if absent on the
	// source device. Restore tolerates older v1 payloads that only had
	// adblock.
	Adblock  map[string]any         `json:"adblock,omitempty"`
	Display  json.RawMessage        `json:"display,omitempty"`
	Clients  json.RawMessage        `json:"clients,omitempty"`
	Schedule json.RawMessage        `json:"schedule,omitempty"`
	Tokens   json.RawMessage        `json:"tokens,omitempty"`
}

// readFileOrNil returns the file contents as a json.RawMessage if present
// and non-empty. It does NOT validate JSON; the restore side is responsible
// for parse-or-error.
func readRawJSON(path string) json.RawMessage {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 { return nil }
	return json.RawMessage(b)
}

func configBackup(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	kv, _ := readFile("/proc/version")
	adbText, _ := readFile(adblockFile)
	bk := backupV2{
		Format:    "orbix.backup",
		Version:   "2",
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Device: map[string]any{
			"hostname": host,
			"kernel":   firstLine(kv),
			"firmware": "ORB400L_V1.2.0_BVZRT (orbix-" + version + ")",
		},
		Adblock:  map[string]any{"hosts": adbText},
		Display:  readRawJSON(displayCfgPath),
		Clients:  readRawJSON(clientsFile),
		Schedule: readRawJSON(scheduleFile),
		Tokens:   readRawJSON(tokensFile),
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=orbix-backup.json")
	_ = json.NewEncoder(w).Encode(bk)
}

func configRestore(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil { writeErr(w, 400, err.Error()); return }
	var bk backupV2
	if err := json.Unmarshal(body, &bk); err != nil { writeErr(w, 400, err.Error()); return }
	if bk.Format != "orbix.backup" { writeErr(w, 400, "not an orbix.backup file"); return }
	if bk.Version != "1" && bk.Version != "2" {
		writeErr(w, 400, "unsupported backup version: " + bk.Version); return
	}
	applied := []string{}
	writeAtomic := func(path string, data []byte, mode os.FileMode) error {
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, data, mode); err != nil { return err }
		return os.Rename(tmp, path)
	}
	// adblock (hosts text -> SIGHUP dnsmasq)
	if bk.Adblock != nil {
		if hosts, ok := bk.Adblock["hosts"].(string); ok {
			if err := writeAtomic(adblockFile, []byte(hosts), 0644); err == nil {
				applied = append(applied, "adblock")
				if pb, e := os.ReadFile(dnsmasqPidFile); e == nil {
					if pid, _ := strconv.Atoi(strings.TrimSpace(string(pb))); pid > 0 {
						_ = syscall.Kill(pid, syscall.SIGHUP)
					}
				}
			}
		}
	}
	// display, clients, schedule, tokens: raw JSON; replace file atomically.
	if len(bk.Display) > 0  { if writeAtomic(displayCfgPath, bk.Display, 0644) == nil { applied = append(applied, "display") } }
	if len(bk.Clients) > 0  { if writeAtomic(clientsFile,    bk.Clients, 0644) == nil { applied = append(applied, "clients") } }
	if len(bk.Schedule) > 0 { if writeAtomic(scheduleFile,   bk.Schedule, 0644) == nil { applied = append(applied, "schedule") } }
	if len(bk.Tokens) > 0   { if writeAtomic(tokensFile,     bk.Tokens, 0600) == nil { applied = append(applied, "tokens") } }
	writeJSON(w, 200, map[string]any{"restored": applied})
}

/* ---------- middleware ---------- */

func logReq(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s (%s)", r.RemoteAddr, r.Method, r.URL.Path, time.Since(start))
	})
}

/* ---------- main ---------- */

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	root := flag.String("root", "/opt/orbix/web", "web root (static files)")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health",        health)
	mux.HandleFunc("/api/v1/device/info",   deviceInfo)
	mux.HandleFunc("/api/v1/device/stats",  deviceStats)
	mux.HandleFunc("/api/v1/wifi/ssids",    wifiSSIDs)
	mux.HandleFunc("/api/v1/config/backup",  configBackup)
	mux.HandleFunc("/api/v1/config/restore", configRestore)
	mux.HandleFunc("/api/v1/adblock", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:   adblockGet(w, r)
		case http.MethodPut, http.MethodPost: adblockPut(w, r)
		default:               w.Header().Set("Allow", "GET, PUT, POST"); writeErr(w, 405, "method not allowed")
		}
	})

	fs := http.FileServer(http.Dir(*root))
	applyRegistrations(mux)
	mux.Handle("/", fs)

	addrShown := *addr
	if strings.HasPrefix(addrShown, ":") {
		addrShown = "0.0.0.0" + addrShown
	}
	fmt.Fprintf(os.Stderr, "orbix-api %s listening on %s, web root %s\n", version, addrShown, *root)
	if err := http.ListenAndServe(*addr, logReq(requireAuth(mux))); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
