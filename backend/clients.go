// Named clients: adds human labels + notes + block flag to the ARP table.
// Annotations stored in /data/hacks/etc/clients.json keyed by MAC.
package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
)

const clientsFile = "/data/hacks/etc/clients.json"

type clientAnnot struct {
	Label   string `json:"label"`
	Note    string `json:"note"`
	Blocked bool   `json:"blocked"`
}

var (
	annotMu sync.RWMutex
	annots  = map[string]clientAnnot{}
	annotsLoaded bool
)

func loadAnnots() {
	annotMu.Lock(); defer annotMu.Unlock()
	if annotsLoaded { return }
	annotsLoaded = true
	b, err := os.ReadFile(clientsFile); if err != nil { return }
	_ = json.Unmarshal(b, &annots)
}

func saveAnnots() error {
	annotMu.RLock(); defer annotMu.RUnlock()
	b, err := json.MarshalIndent(annots, "", "  "); if err != nil { return err }
	tmp := clientsFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil { return err }
	return os.Rename(tmp, clientsFile)
}

type clientRow struct {
	IP      string      `json:"ip"`
	MAC     string      `json:"mac"`
	Label   string      `json:"label"`
	Note    string      `json:"note"`
	Blocked bool        `json:"blocked"`
}

func clientsHandler(w http.ResponseWriter, r *http.Request) {
	loadAnnots()
	switch r.Method {
	case "GET":
		// read /proc/net/arp filtered to bridge0, join with annotations
		arp, err := os.ReadFile("/proc/net/arp")
		if err != nil { writeErr(w, 500, err.Error()); return }
		var rows []clientRow
		annotMu.RLock()
		lines := strings.Split(string(arp), "\n")
		for i, ln := range lines {
			if i == 0 || ln == "" { continue }
			f := strings.Fields(ln)
			if len(f) < 6 || f[5] != "bridge0" || f[2] == "0x0" { continue }
			ip, mac := f[0], strings.ToLower(f[3])
			row := clientRow{IP: ip, MAC: mac}
			if a, ok := annots[mac]; ok {
				row.Label, row.Note, row.Blocked = a.Label, a.Note, a.Blocked
			}
			rows = append(rows, row)
		}
		annotMu.RUnlock()
		writeJSON(w, 200, rows)
	case "POST", "PUT":
		var in struct {
			MAC     string `json:"mac"`
			Label   string `json:"label"`
			Note    string `json:"note"`
			Blocked bool   `json:"blocked"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, 400, err.Error()); return
		}
		if in.MAC == "" { writeErr(w, 400, "mac required"); return }
		mac := strings.ToLower(in.MAC)
		annotMu.Lock()
		if in.Label == "" && in.Note == "" && !in.Blocked {
			delete(annots, mac)
		} else {
			annots[mac] = clientAnnot{Label: in.Label, Note: in.Note, Blocked: in.Blocked}
		}
		annotMu.Unlock()
		if err := saveAnnots(); err != nil {
			writeErr(w, 500, err.Error()); return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeErr(w, 405, "GET or POST")
	}
}

func init() {
	Register("/api/v1/clients", clientsHandler)
}
