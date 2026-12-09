// orbix-api: tiny HTTP server for the RC400L admin.
//
// Scope right now: serves /opt/orbix/web/* as static files and exposes a
// /api/v1 namespace. Auth is stubbed; everything else is mocked just enough
// for the Preact frontend to render the Linksys-style dashboard. Real
// endpoints (WiFi, SMS, etc) follow -- they'll proxy to QCMAP's /action/*
// surface or read the on-device XML configs directly.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"time"
)

var (
	version   = "0.1.0"
	buildTime = time.Now().Format(time.RFC3339)
	started   = time.Now()
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": version,
		"uptime":  time.Since(started).Round(time.Second).String(),
		"go":      runtime.Version(),
	})
}

func deviceInfo(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":     "Orbic Speed RC400L",
		"firmware":  "ORB400L_V1.2.0_BVZRT (orbix-" + version + ")",
		"hardware":  "MDM9207 ARMv7 / 160MB RAM",
		"hostname":  host,
		"kernel":    runtimeOSInfo(),
		"serialAbbr": "6d4efff",
	})
}

func runtimeOSInfo() string {
	data, err := os.ReadFile("/proc/version")
	if err != nil {
		return runtime.GOOS + "/" + runtime.GOARCH
	}
	// keep it to the first line
	s := string(data)
	for i, c := range s {
		if c == '\n' {
			return s[:i]
		}
	}
	return s
}

func wifiSSIDs(w http.ResponseWriter, r *http.Request) {
	// stub: four slots per our QCMAP capacity map
	writeJSON(w, http.StatusOK, []map[string]any{
		{"slot": 0, "name": "primary-2.4GHz", "ssid": "Verizon-RC400L-A6", "enabled": true,  "security": "WPA2-AES"},
		{"slot": 1, "name": "primary-5GHz",   "ssid": "Verizon-RC400L-A7", "enabled": false, "security": "WPA2-AES"},
		{"slot": 2, "name": "guest-1",        "ssid": "",                   "enabled": false, "security": "WPA2-AES"},
		{"slot": 3, "name": "guest-2",        "ssid": "",                   "enabled": false, "security": "WPA2-AES"},
	})
}

// request-logging wrapper
func logReq(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s (%s)", r.RemoteAddr, r.Method, r.URL.Path, time.Since(start))
	})
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	root := flag.String("root", "/opt/orbix/web", "web root (static files)")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health",       health)
	mux.HandleFunc("/api/v1/device/info",  deviceInfo)
	mux.HandleFunc("/api/v1/wifi/ssids",   wifiSSIDs)

	// static files last (catch-all /)
	fs := http.FileServer(http.Dir(*root))
	mux.Handle("/", fs)

	log.Printf("orbix-api %s listening on %s, web root %s", version, *addr, *root)
	if err := http.ListenAndServe(*addr, logReq(mux)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
