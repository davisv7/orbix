// WireGuard endpoints. All driven through the on-device `wg` and `ip`
// binaries we ship to /data/hacks/bin/. The kernel modules live in
// /data/hacks/kmod/ and are loaded by hacks.sh at boot.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
)

const (
	wgConf   = "/data/hacks/etc/wg/wg0.conf"
	wgBin    = "/data/hacks/bin/wg"
	ipBin    = "/data/hacks/bin/ip"
	hacksSh  = "/data/hacks/init/hacks.sh"
)

type wgPeer struct {
	PublicKey           string   `json:"publicKey"`
	PresharedKey        string   `json:"presharedKey,omitempty"`
	Endpoint            string   `json:"endpoint,omitempty"`
	AllowedIPs          []string `json:"allowedIPs"`
	PersistentKeepalive int      `json:"persistentKeepalive,omitempty"`
	LatestHandshake     int64    `json:"latestHandshake,omitempty"`
	RxBytes             int64    `json:"rxBytes,omitempty"`
	TxBytes             int64    `json:"txBytes,omitempty"`
}

type wgStatus struct {
	Running    bool     `json:"running"`
	Interface  string   `json:"interface"`
	Address    string   `json:"address"`
	ListenPort int      `json:"listenPort"`
	PublicKey  string   `json:"publicKey"`
	Peers      []wgPeer `json:"peers"`
}

// parseWgShow parses `wg show wg0 dump` — one-line-per-record format.
func parseWgShow(out string) wgStatus {
	s := wgStatus{Interface: "wg0", Peers: []wgPeer{}}
	sc := bufio.NewScanner(strings.NewReader(out))
	first := true
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if first {
			first = false
			// interface line: privkey  pubkey  listen-port  fwmark
			if len(f) >= 3 {
				s.PublicKey = f[1]
				fmt.Sscanf(f[2], "%d", &s.ListenPort)
				s.Running = true
			}
			continue
		}
		// peer line: pubkey  psk  endpoint  allowed-ips  latest-handshake  rx  tx  persistent-keepalive
		if len(f) < 8 { continue }
		p := wgPeer{PublicKey: f[0]}
		if f[1] != "(none)" { p.PresharedKey = f[1] }
		if f[2] != "(none)" { p.Endpoint = f[2] }
		for _, aip := range strings.Split(f[3], ",") {
			if aip = strings.TrimSpace(aip); aip != "" && aip != "(none)" {
				p.AllowedIPs = append(p.AllowedIPs, aip)
			}
		}
		fmt.Sscanf(f[4], "%d", &p.LatestHandshake)
		fmt.Sscanf(f[5], "%d", &p.RxBytes)
		fmt.Sscanf(f[6], "%d", &p.TxBytes)
		if f[7] != "off" {
			fmt.Sscanf(f[7], "%d", &p.PersistentKeepalive)
		}
		s.Peers = append(s.Peers, p)
	}
	return s
}

func wgShow() (wgStatus, error) {
	cmd := exec.Command(wgBin, "show", "wg0", "dump")
	out, err := cmd.Output()
	if err != nil {
		// most likely: interface doesn't exist
		return wgStatus{Running: false, Interface: "wg0"}, nil
	}
	return parseWgShow(string(out)), nil
}

// GET /api/v1/wireguard — current status (interface + peers)
func wireguardStatus(w http.ResponseWriter, r *http.Request) {
	s, _ := wgShow()
	// augment with address from `ip addr`
	if ip, err := exec.Command(ipBin, "-br", "addr", "show", "wg0").Output(); err == nil {
		fields := strings.Fields(string(ip))
		if len(fields) >= 3 {
			s.Address = fields[2]
		}
	}
	writeJSON(w, 200, s)
}

type wgSetReq struct {
	Peer wgPeer `json:"peer"`
}

// POST /api/v1/wireguard/peers — add or update a peer
func wireguardPeerSet(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in wgSetReq
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	p := in.Peer
	if p.PublicKey == "" { writeErr(w, 400, "publicKey required"); return }
	if len(p.AllowedIPs) == 0 { writeErr(w, 400, "allowedIPs required"); return }

	args := []string{"set", "wg0", "peer", p.PublicKey}
	if p.Endpoint != "" {
		args = append(args, "endpoint", p.Endpoint)
	}
	args = append(args, "allowed-ips", strings.Join(p.AllowedIPs, ","))
	if p.PersistentKeepalive > 0 {
		args = append(args, "persistent-keepalive", fmt.Sprintf("%d", p.PersistentKeepalive))
	}
	if p.PresharedKey != "" {
		// wg set requires a file for PSK; write to a temp
		f, _ := os.CreateTemp("", "wgpsk-*")
		f.WriteString(p.PresharedKey)
		f.Close()
		args = append(args, "preshared-key", f.Name())
		defer os.Remove(f.Name())
	}
	if out, err := exec.Command(wgBin, args...).CombinedOutput(); err != nil {
		writeErr(w, 500, string(out) + "; " + err.Error()); return
	}
	persistWgConf()
	wireguardStatus(w, r)
}

// DELETE /api/v1/wireguard/peers/<pubkey>
func wireguardPeerDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != "DELETE" { writeErr(w, 405, "DELETE only"); return }
	pub := strings.TrimPrefix(r.URL.Path, "/api/v1/wireguard/peers/")
	if pub == "" { writeErr(w, 400, "need public key"); return }
	out, err := exec.Command(wgBin, "set", "wg0", "peer", pub, "remove").CombinedOutput()
	if err != nil {
		writeErr(w, 500, string(out) + "; " + err.Error()); return
	}
	persistWgConf()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// POST /api/v1/wireguard/down — delete wg0 interface (modules stay loaded)
func wireguardDown(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	exec.Command(ipBin, "link", "del", "wg0").Run()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// POST /api/v1/wireguard/up — run hacks.sh wg-reload (re-apply config)
func wireguardUp(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	out, err := exec.Command(hacksSh, "wg-reload").CombinedOutput()
	if err != nil {
		writeErr(w, 500, string(out) + "; " + err.Error()); return
	}
	writeJSON(w, 200, map[string]any{"output": string(out)})
}

// persistWgConf regenerates /data/hacks/etc/wg/wg0.conf from the live state
// so changes survive reboot.
func persistWgConf() {
	cur, _ := wgShow()
	// keep privkey + interface metadata from existing conf; replace Peer blocks.
	existing, _ := os.ReadFile(wgConf)
	// extract [Interface] section verbatim
	iface := []string{"[Interface]"}
	in := false
	for _, ln := range strings.Split(string(existing), "\n") {
		t := strings.TrimSpace(ln)
		if t == "[Interface]" { in = true; continue }
		if strings.HasPrefix(t, "[") { in = false; continue }
		if in && t != "" { iface = append(iface, ln) }
	}
	out := strings.Join(iface, "\n") + "\n"
	for _, p := range cur.Peers {
		out += "\n[Peer]\n"
		out += "PublicKey = " + p.PublicKey + "\n"
		if p.PresharedKey != "" { out += "PresharedKey = " + p.PresharedKey + "\n" }
		if p.Endpoint != ""     { out += "Endpoint = " + p.Endpoint + "\n" }
		if len(p.AllowedIPs) > 0 { out += "AllowedIPs = " + strings.Join(p.AllowedIPs, ",") + "\n" }
		if p.PersistentKeepalive > 0 {
			out += fmt.Sprintf("PersistentKeepalive = %d\n", p.PersistentKeepalive)
		}
	}
	tmp := wgConf + ".tmp"
	os.WriteFile(tmp, []byte(out), 0600)
	os.Rename(tmp, wgConf)
}

// POST /api/v1/wireguard/genkey — convenience: pipes `wg genkey | wg pubkey`
func wireguardGenkey(w http.ResponseWriter, r *http.Request) {
	priv, err := exec.Command(wgBin, "genkey").Output()
	if err != nil { writeErr(w, 500, err.Error()); return }
	privS := strings.TrimSpace(string(priv))
	pubCmd := exec.Command(wgBin, "pubkey")
	pubCmd.Stdin = strings.NewReader(privS)
	pub, err := pubCmd.Output()
	if err != nil { writeErr(w, 500, err.Error()); return }
	writeJSON(w, 200, map[string]string{
		"privateKey": privS,
		"publicKey":  strings.TrimSpace(string(pub)),
	})
}

func init() {
	Register("/api/v1/wireguard",         wireguardStatus)
	Register("/api/v1/wireguard/peers",   wireguardPeerSet)
	Register("/api/v1/wireguard/peers/",  wireguardPeerDelete)
	Register("/api/v1/wireguard/up",      wireguardUp)
	Register("/api/v1/wireguard/down",    wireguardDown)
	Register("/api/v1/wireguard/genkey",  wireguardGenkey)
}
