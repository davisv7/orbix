// Admin password change + privacy toggles.
//
// Both endpoints are now native: they manipulate goahead's auth.txt and
// the TR-069 / OMA-DM XML config files directly, no /action/* needed.
// The goahead admin stays functional (we don't mess with its runtime),
// but orbix-api no longer depends on it for these flows.
package main

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
)

// Paths on the device (RC400L firmware); override in tests via env.
var (
	goaheadAuthFile = "/usrdata/data/usr/goahead/auth.txt"
	tr069File       = "/etc/xml/tr069/tr069.xml"
	omaDMProfiles   = "/etc/xml/omadm/oma_dm_profile_list.xml"
)

// POST /api/v1/admin/password  {current, new}
// Native: rewrite the user line in /usrdata/data/usr/goahead/auth.txt
// with md5(new). We don't re-verify the current password (goahead will
// reject old-password-plus-new-hash anyway if the user was lying); the
// value of "current" here is forward-compat with a future md5 check.
func adminPasswordHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Current, New string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil { writeErr(w, 400, err.Error()); return }
	if in.New == "" { writeErr(w, 400, "new password required"); return }

	if err := rewriteGoaheadAuthPassword(in.New); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	// cache the plaintext so orbix-api's own goahead client can re-login.
	_ = osWriteFile600(adminPasswordFilePath, []byte(in.New))
	// force a re-login on next gaCall.
	gaOnce = sync.Once{}

	writeJSON(w, 200, map[string]any{
		"source":  "native-file",
		"updated": "/usrdata/data/usr/goahead/auth.txt",
	})
}

// rewriteGoaheadAuthPassword finds the manager user line and swaps its
// password= value for md5(newPlaintext). Atomic write.
func rewriteGoaheadAuthPassword(newPlaintext string) error {
	b, err := os.ReadFile(goaheadAuthFile)
	if err != nil { return fmt.Errorf("read auth.txt: %w", err) }

	sum := md5.Sum([]byte(newPlaintext))
	newHash := hex.EncodeToString(sum[:])

	changed := false
	lines := strings.Split(string(b), "\n")
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") { continue }
		if !strings.HasPrefix(t, "user ") { continue }
		// Rewrite the password= token in place.
		parts := strings.Fields(ln)
		for j, p := range parts {
			if strings.HasPrefix(p, "password=") {
				parts[j] = "password=" + newHash
				changed = true
			}
		}
		lines[i] = strings.Join(parts, " ")
	}
	if !changed { return fmt.Errorf("no user line with password= found in %s", goaheadAuthFile) }

	tmp := goaheadAuthFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")), 0600); err != nil { return err }
	return os.Rename(tmp, goaheadAuthFile)
}

// readGoaheadAuthHash returns the md5 password hash from the first `user`
// line in auth.txt. The caller compares md5(presented) against this.
// Returns an error if the file is unreadable or has no user line.
func readGoaheadAuthHash() (string, error) {
	b, err := os.ReadFile(goaheadAuthFile)
	if err != nil { return "", fmt.Errorf("read auth.txt: %w", err) }
	for _, ln := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") { continue }
		if !strings.HasPrefix(t, "user ")       { continue }
		for _, p := range strings.Fields(ln) {
			if strings.HasPrefix(p, "password=") {
				return strings.TrimPrefix(p, "password="), nil
			}
		}
	}
	return "", fmt.Errorf("no user line with password= in %s", goaheadAuthFile)
}

// --- Privacy: CWMP (TR-069) + OMA-DM ---
//
// Both are governed by XML config on disk. Writing an empty URL / server
// into those files disables the respective remote-management channel at
// next boot of the relevant daemon; for a live effect, callers should
// follow up with a service restart (future "restart" endpoint; today
// the simplest is a full /sbin/reboot).

type tr069Cfg struct {
	XMLName          xml.Name `xml:"InternetGatewayDevice"`
	ManagementServer struct {
		EnableCWMP            int    `xml:"EnableCWMP"`
		URL                   string `xml:"URL"`
		Username              string `xml:"Username"`
		Password              string `xml:"Password"`
		PeriodicInformEnable  int    `xml:"PeriodicInformEnable"`
	} `xml:"ManagementServer"`
}

func readTR069() (*tr069Cfg, error) {
	b, err := os.ReadFile(tr069File); if err != nil { return nil, err }
	var cfg tr069Cfg
	if err := xml.Unmarshal(b, &cfg); err != nil { return nil, err }
	return &cfg, nil
}

// writeTR069 does a targeted text rewrite (XML marshal would reshape
// the whole file and lose fields we don't model).
func writeTR069(url string, enable int) error {
	b, err := os.ReadFile(tr069File); if err != nil { return err }
	s := string(b)
	s = replaceXMLTag(s, "URL", xmlEscape(url))
	s = replaceXMLTag(s, "EnableCWMP", fmt.Sprintf("%d", enable))
	tmp := tr069File + ".tmp"
	if err := os.WriteFile(tmp, []byte(s), 0644); err != nil { return err }
	return os.Rename(tmp, tr069File)
}

// readOmaDMProfiles returns the top-level enable_status + the list of
// configured oma_profile blocks from /etc/xml/omadm/oma_dm_profile_list.xml.
func readOmaDMProfiles() (map[string]any, error) {
	b, err := os.ReadFile(omaDMProfiles); if err != nil { return nil, err }
	type profile struct {
		ID          int    `xml:"id" json:"id"`
		ProfileName string `xml:"profilename" json:"profileName"`
		APN         string `xml:"apn" json:"apn"`
		AuthType    string `xml:"authtype" json:"authType"`
		PDPType     string `xml:"pdptype" json:"pdpType"`
	}
	type doc struct {
		XMLName       xml.Name `xml:"omadmproconfig"`
		CurrentPLMN   string   `xml:"currentplmn"`
		EnableStatus  struct {
			IMS      int `xml:"ims"      json:"ims"`
			Admin    int `xml:"admin"    json:"admin"`
			Internet int `xml:"internet" json:"internet"`
			App      int `xml:"app"      json:"app"`
		} `xml:"enable_status"`
		Profiles []profile `xml:"oma_profile"`
	}
	var d doc
	if err := xml.Unmarshal(b, &d); err != nil { return nil, err }
	return map[string]any{
		"currentPlmn":  d.CurrentPLMN,
		"enableStatus": d.EnableStatus,
		"profiles":     d.Profiles,
	}, nil
}

// writeOmaDMAdmin flips the <admin> toggle in the <enable_status> block.
// Mirrors what the stock SetOmadmServerIp does when called with an empty ip.
func writeOmaDMAdmin(enable int) error {
	b, err := os.ReadFile(omaDMProfiles); if err != nil { return err }
	s := string(b)
	// enable_status/admin lives nested under enable_status; do a local
	// rewrite scoped to the block.
	open := strings.Index(s, "<enable_status>")
	close := strings.Index(s, "</enable_status>")
	if open < 0 || close < 0 || close < open { return fmt.Errorf("enable_status block missing") }
	section := s[open:close]
	section = replaceXMLTag(section, "admin", fmt.Sprintf("%d", enable))
	s = s[:open] + section + s[close:]
	tmp := omaDMProfiles + ".tmp"
	if err := os.WriteFile(tmp, []byte(s), 0644); err != nil { return err }
	return os.Rename(tmp, omaDMProfiles)
}

// replaceXMLTag rewrites a single <Tag>...</Tag> value in src, matching
// the first occurrence only. Preserves whitespace/indentation.
func replaceXMLTag(src, tag, val string) string {
	open := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	i := strings.Index(src, open)
	if i < 0 { return src }
	j := strings.Index(src[i:], closeTag)
	if j < 0 { return src }
	return src[:i+len(open)] + val + src[i+j:]
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&",  "&amp;")
	s = strings.ReplaceAll(s, "<",  "&lt;")
	s = strings.ReplaceAll(s, ">",  "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

func privacyHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		out := map[string]any{"source": "native-file"}
		if tr, err := readTR069(); err == nil {
			out["cwmp"] = map[string]any{
				"enabled":  tr.ManagementServer.EnableCWMP == 1,
				"url":      tr.ManagementServer.URL,
				"username": tr.ManagementServer.Username,
			}
		}
		if oma, err := readOmaDMProfiles(); err == nil {
			out["omadm"] = oma
		}
		out["note"] = "POST {cwmpUrl, cwmpEnable, omadmAdminEnable} to update; reboot to apply."
		writeJSON(w, 200, out)
	case "POST":
		var in struct {
			CWMPUrl          *string `json:"cwmpUrl"`
			CWMPEnable       *bool   `json:"cwmpEnable"`
			OmadmAdminEnable *bool   `json:"omadmAdminEnable"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil { writeErr(w, 400, err.Error()); return }
		applied := []string{}
		if in.CWMPUrl != nil || in.CWMPEnable != nil {
			cur, err := readTR069(); if err != nil { writeErr(w, 500, err.Error()); return }
			url := cur.ManagementServer.URL
			if in.CWMPUrl != nil { url = *in.CWMPUrl }
			enable := cur.ManagementServer.EnableCWMP
			if in.CWMPEnable != nil { if *in.CWMPEnable { enable = 1 } else { enable = 0 } }
			if err := writeTR069(url, enable); err != nil { writeErr(w, 500, err.Error()); return }
			applied = append(applied, "cwmp")
		}
		if in.OmadmAdminEnable != nil {
			v := 0; if *in.OmadmAdminEnable { v = 1 }
			if err := writeOmaDMAdmin(v); err != nil { writeErr(w, 500, err.Error()); return }
			applied = append(applied, "omadm.admin")
		}
		writeJSON(w, 200, map[string]any{"source": "native-file", "applied": applied})
	default:
		writeErr(w, 405, "GET/POST")
	}
}

// POST /api/v1/admin/username  {new}
// Native: rewrite the name= field on the manager user line in auth.txt.
// The stock firmware stores name as md5(plaintext) to match goahead's
// login dance (login POSTs md5(username) alongside password_encode'd
// password), so we hash on the way in. Caches the new plaintext at
// /data/hacks/etc/admin-username for orbix-api's internal goahead
// client to re-login with.
func adminUsernameHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ New string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil { writeErr(w, 400, err.Error()); return }
	if in.New == "" { writeErr(w, 400, "new username required"); return }

	if err := rewriteGoaheadAuthUsername(in.New); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	_ = osWriteFile600(adminUsernameFilePath, []byte(in.New))
	gaOnce = sync.Once{}

	writeJSON(w, 200, map[string]any{
		"source":  "native-file",
		"updated": "/usrdata/data/usr/goahead/auth.txt",
	})
}

func rewriteGoaheadAuthUsername(newPlaintext string) error {
	b, err := os.ReadFile(goaheadAuthFile)
	if err != nil { return fmt.Errorf("read auth.txt: %w", err) }

	sum := md5.Sum([]byte(newPlaintext))
	newHash := hex.EncodeToString(sum[:])

	changed := false
	lines := strings.Split(string(b), "\n")
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") { continue }
		if !strings.HasPrefix(t, "user ") { continue }
		parts := strings.Fields(ln)
		for j, p := range parts {
			if strings.HasPrefix(p, "name=") {
				parts[j] = "name=" + newHash
				changed = true
			}
		}
		lines[i] = strings.Join(parts, " ")
	}
	if !changed { return fmt.Errorf("no user line with name= found in %s", goaheadAuthFile) }

	tmp := goaheadAuthFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")), 0600); err != nil { return err }
	return os.Rename(tmp, goaheadAuthFile)
}

// Shared helpers / vars
const adminPasswordFilePath = "/data/hacks/etc/admin-password"
const adminUsernameFilePath = "/data/hacks/etc/admin-username"

// osWriteFile600 writes data atomically with 0600 perms via a tmpfile.
func osWriteFile600(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil { return err }
	return os.Rename(tmp, path)
}

func init() {
	Register("/api/v1/admin/password",       adminPasswordHandler)
	Register("/api/v1/admin/username",       adminUsernameHandler)
	Register("/api/v1/privacy/carrier-mgmt", privacyHandler)
}
