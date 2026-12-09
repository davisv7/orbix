// Display settings: controls for the orbic-screens / orbic-idled daemons.
// Stored as JSON at /data/hacks/etc/display.json. The orbic-idled process
// re-reads it on SIGHUP (not yet implemented in the C side; TODO).
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const displayCfgPath = "/data/hacks/etc/display.json"
const pixelartDir    = "/data/hacks/etc/pixelart"

type displayCfg struct {
	Enabled      bool     `json:"enabled"`        // auto-fire screensaver after idle
	IdleSeconds  int      `json:"idleSeconds"`    // seconds of input idle before start
	CycleSeconds int      `json:"cycleSeconds"`   // seconds per screen
	Screens      []string `json:"screens"`        // ordered: spiral, pixelart, qrwifi
	PixelArt     []string `json:"pixelArt"`       // enabled .rgb565 filenames (nil = all)
	ShowQRForAll bool     `json:"showQrForAllSsids"` // all enabled SSIDs vs primary only
}

func defaultDisplayCfg() displayCfg {
	return displayCfg{
		Enabled: true, IdleSeconds: 60, CycleSeconds: 15,
		Screens: []string{"spiral", "pixelart", "qrwifi"},
		ShowQRForAll: true,
	}
}

func readDisplayCfg() displayCfg {
	cfg := defaultDisplayCfg()
	if b, err := os.ReadFile(displayCfgPath); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	return cfg
}

func writeDisplayCfg(cfg displayCfg) error {
	b, err := json.MarshalIndent(cfg, "", "  "); if err != nil { return err }
	tmp := displayCfgPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil { return err }
	return os.Rename(tmp, displayCfgPath)
}

// GET  /api/v1/display  -- cfg + available pixel art
// POST /api/v1/display  -- replace cfg
func displayHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		writeJSON(w, 200, map[string]any{
			"config":    readDisplayCfg(),
			"available": listPixelArt(),
		})
	case "POST", "PUT":
		var in displayCfg
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, 400, err.Error()); return
		}
		if err := writeDisplayCfg(in); err != nil {
			writeErr(w, 500, err.Error()); return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "config": in})
	default:
		writeErr(w, 405, "GET or POST")
	}
}

// GET /api/v1/display/pixelart/<name> -- serves the raw .rgb565 bytes.
// POST /api/v1/display/pixelart -- upload a new piece (multipart/form-data not yet supported).
func pixelArtFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/v1/display/pixelart/")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		writeErr(w, 400, "bad name"); return
	}
	path := filepath.Join(pixelartDir, name)
	b, err := os.ReadFile(path)
	if err != nil { writeErr(w, 404, err.Error()); return }
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(b)
}

func listPixelArt() []string {
	f, err := os.Open(pixelartDir); if err != nil { return nil }
	defer f.Close()
	names, _ := f.Readdirnames(-1)
	var out []string
	for _, n := range names {
		if strings.HasSuffix(n, ".rgb565") { out = append(out, n) }
	}
	return out
}

func init() {
	Register("/api/v1/display",            displayHandler)
	Register("/api/v1/display/pixelart/",  pixelArtFile)
}
