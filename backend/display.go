// Display settings: controls for the orbic-screens / orbic-idled daemons.
// Stored as JSON at /data/hacks/etc/display.json. The orbic-idled process
// re-reads it on SIGHUP (not yet implemented in the C side; TODO).
package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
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

// GET /api/v1/display/pixelart/<name>      -- serves the raw .rgb565 bytes.
// GET /api/v1/display/pixelart/<name>.png  -- transcodes on the fly to PNG
// so <img src=> can render a thumbnail in the Display page without any
// client-side decoding of the display's native 16-bit format.
// POST /api/v1/display/pixelart -- upload a new piece (multipart/form-data not yet supported).
func pixelArtFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/v1/display/pixelart/")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		writeErr(w, 400, "bad name"); return
	}
	asPNG := strings.HasSuffix(name, ".png")
	if asPNG { name = strings.TrimSuffix(name, ".png") }
	if !strings.HasSuffix(name, ".rgb565") {
		writeErr(w, 400, "need .rgb565 (or .rgb565.png) extension"); return
	}
	path := filepath.Join(pixelartDir, name)
	b, err := os.ReadFile(path)
	if err != nil { writeErr(w, 404, err.Error()); return }
	if asPNG {
		img, err := decodeRGB565(b, 128, 128)
		if err != nil { writeErr(w, 500, err.Error()); return }
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			writeErr(w, 500, err.Error()); return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(buf.Bytes())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(b)
}

// decodeRGB565 parses a little-endian RGB565 pixel buffer into image.RGBA.
// Matches pixelart/png2rgb565.py's byte order.
func decodeRGB565(src []byte, width, height int) (*image.RGBA, error) {
	want := width * height * 2
	if len(src) < want {
		return nil, &rgb565Err{want: want, got: len(src)}
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			i := (y*width + x) * 2
			v := uint16(src[i]) | uint16(src[i+1])<<8 // little-endian
			r5 := (v >> 11) & 0x1f
			g6 := (v >> 5)  & 0x3f
			b5 := v         & 0x1f
			// Expand to 8-bit by replicating MSBs into the low bits
			// (standard rgb565->rgb888 widening, preserves 0xff at saturation).
			r8 := uint8((r5 << 3) | (r5 >> 2))
			g8 := uint8((g6 << 2) | (g6 >> 4))
			b8 := uint8((b5 << 3) | (b5 >> 2))
			img.SetRGBA(x, y, color.RGBA{R: r8, G: g8, B: b8, A: 0xff})
		}
	}
	return img, nil
}

type rgb565Err struct{ want, got int }
func (e *rgb565Err) Error() string {
	return "rgb565: want " + itoa(e.want) + " bytes, got " + itoa(e.got)
}
func itoa(n int) string {
	if n == 0 { return "0" }
	neg := n < 0; if neg { n = -n }
	var b [20]byte; i := len(b)
	for n > 0 { i--; b[i] = byte('0'+n%10); n /= 10 }
	if neg { i--; b[i] = '-' }
	return string(b[i:])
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
