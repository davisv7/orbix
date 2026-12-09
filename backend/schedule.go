// Scheduled Wi-Fi: windows in which Wi-Fi is on/off. Stored at
// /data/hacks/etc/wifi-schedule.json. A separate tiny loop (either
// orbic-idled or a new orbix-schedule binary) evaluates the current
// time against the windows and flips Wi-Fi via QCMAP. For now the
// API just stores the schedule; enforcement is a follow-up.
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"time"
)

const scheduleFile = "/data/hacks/etc/wifi-schedule.json"

type scheduleWindow struct {
	Days   []string `json:"days"`   // ["Mon", "Tue", ...]
	From   string   `json:"from"`   // "08:00"
	To     string   `json:"to"`     // "22:00"
	Enable bool     `json:"enable"` // if false, Wi-Fi is OFF during this window
}

type wifiSchedule struct {
	Enabled bool             `json:"enabled"`
	Windows []scheduleWindow `json:"windows"`
}

func scheduleHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		var s wifiSchedule
		if b, err := os.ReadFile(scheduleFile); err == nil {
			_ = json.Unmarshal(b, &s)
		}
		s.Enabled = s.Enabled  // noop; marshal
		writeJSON(w, 200, map[string]any{
			"schedule": s,
			"now":      time.Now().Format(time.RFC3339),
			"weekday":  time.Now().Weekday().String()[:3],
		})
	case "POST", "PUT":
		var in wifiSchedule
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, 400, err.Error()); return
		}
		b, _ := json.MarshalIndent(in, "", "  ")
		tmp := scheduleFile + ".tmp"
		if err := os.WriteFile(tmp, b, 0644); err != nil { writeErr(w, 500, err.Error()); return }
		if err := os.Rename(tmp, scheduleFile); err != nil { writeErr(w, 500, err.Error()); return }
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		writeErr(w, 405, "GET/POST")
	}
}

func init() { Register("/api/v1/wifi/schedule", scheduleHandler) }
