// orbix-schedule: evaluates /data/hacks/etc/wifi-schedule.json once a
// minute and flips the Wi-Fi interface(s) up/down to match.
//
// Schedule JSON shape:
//   {
//     "enabled": bool,                       // master switch
//     "windows": [                           // zero or more windows
//       { "days": ["Mon","Tue",...],         // ISO abbreviations
//         "from": "HH:MM",                   // local time, 24h
//         "to":   "HH:MM",                   // local time, 24h
//         "enable": bool                     // desired Wi-Fi state in window
//       }
//     ]
//   }
//
// Semantics:
//   - If "enabled" is false, the daemon does nothing.
//   - For each tick: filter windows matching today-and-now; the LAST such
//     window wins (so you can stack an exception after a broader rule).
//   - If no window matches, the daemon leaves Wi-Fi alone -- manual
//     overrides done between schedule flips are respected.
//   - Flipping = `ip link set <iface> up|down`. Default iface list is
//     "wlan0"; override with the ORBIX_SCHEDULE_IFACES env var
//     (space-separated).
//
// Enforcement granularity is 1 minute. The daemon also debounces on
// last-applied state so we only exec when a change is needed.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"
)

const scheduleFile = "/data/hacks/etc/wifi-schedule.json"

type scheduleWindow struct {
	Days   []string `json:"days"`
	From   string   `json:"from"`
	To     string   `json:"to"`
	Enable bool     `json:"enable"`
}

type wifiSchedule struct {
	Enabled bool             `json:"enabled"`
	Windows []scheduleWindow `json:"windows"`
}

// three-letter day abbreviations, matching time.Weekday[:3].
var weekdayAbbr = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// parseHHMM returns minute-of-day for "HH:MM", or -1 on malformed input.
func parseHHMM(s string) int {
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 { return -1 }
	h, m := 0, 0
	if _, err := fmt.Sscanf(parts[0], "%d", &h); err != nil { return -1 }
	if _, err := fmt.Sscanf(parts[1], "%d", &m); err != nil { return -1 }
	if h < 0 || h > 23 || m < 0 || m > 59 { return -1 }
	return h*60 + m
}

// windowActive reports whether the window covers `now`.
// Wrap-around (e.g., from="22:00" to="06:00") is supported: if "to" <=
// "from", we treat the window as crossing midnight.
func windowActive(w scheduleWindow, now time.Time) bool {
	today := weekdayAbbr[int(now.Weekday())]
	yesterday := weekdayAbbr[(int(now.Weekday())+6)%7]
	from := parseHHMM(w.From); to := parseHHMM(w.To)
	if from < 0 || to < 0 { return false }
	minsNow := now.Hour()*60 + now.Minute()
	if to > from {
		// Same-day window.
		for _, d := range w.Days {
			if d == today && minsNow >= from && minsNow < to { return true }
		}
		return false
	}
	// Wrap-around: active from `from` on day D to `to` on day D+1.
	for _, d := range w.Days {
		if d == today && minsNow >= from { return true }
		if d == yesterday && minsNow < to { return true }
	}
	return false
}

// desiredState returns the schedule's current verdict and whether any
// window matched. When no window matches, the caller should not touch
// Wi-Fi state.
func desiredState(sch *wifiSchedule, now time.Time) (enable, matched bool) {
	for _, w := range sch.Windows {
		if windowActive(w, now) {
			enable = w.Enable
			matched = true
		}
	}
	return
}

func readSchedule() (*wifiSchedule, error) {
	b, err := os.ReadFile(scheduleFile)
	if err != nil { return nil, err }
	var s wifiSchedule
	if err := json.Unmarshal(b, &s); err != nil { return nil, err }
	return &s, nil
}

func setIface(iface string, up bool) error {
	state := "down"; if up { state = "up" }
	out, err := exec.Command("/sbin/ip", "link", "set", iface, state).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ip link set %s %s: %w: %s", iface, state, err, string(out))
	}
	return nil
}

func main() {
	ifacesEnv := os.Getenv("ORBIX_SCHEDULE_IFACES")
	if ifacesEnv == "" { ifacesEnv = "wlan0" }
	ifaces := strings.Fields(ifacesEnv)
	log.Printf("orbix-schedule starting; ifaces=%v", ifaces)

	// applied is nil until we've issued at least one flip; nil forces
	// the first tick to assert whatever the schedule says.
	var applied *bool
	tick := func() {
		sch, err := readSchedule()
		if err != nil {
			// Missing file is not an error; just wait.
			if !os.IsNotExist(err) { log.Printf("read schedule: %v", err) }
			return
		}
		if !sch.Enabled { return }
		want, matched := desiredState(sch, time.Now())
		if !matched { return }
		if applied != nil && *applied == want { return }
		for _, i := range ifaces {
			if err := setIface(i, want); err != nil { log.Printf("%v", err) }
		}
		applied = &want
		log.Printf("applied enable=%v", want)
	}

	// Fire immediately on start so a freshly-rebooted puck lines up
	// with the schedule without waiting for the first tick.
	tick()
	t := time.NewTicker(1 * time.Minute)
	defer t.Stop()
	for range t.C { tick() }
}
