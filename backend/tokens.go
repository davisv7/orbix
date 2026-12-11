// API tokens: bearer tokens for scripted access to /api/v1 and session
// tokens minted by the password-login flow (see auth.go).
//
// Storage: /data/hacks/etc/tokens.json. The file is fail-closed: a parse
// error is surfaced via tokensLoadStatus() so the middleware can return
// 503 instead of silently zeroing the auth set.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const tokensFile = "/data/hacks/etc/tokens.json"

type token struct {
	Name    string `json:"name"`
	Created string `json:"created"`
	Scope   string `json:"scope"`             // reserved; always "admin" for now
	Expires string `json:"expires,omitempty"` // RFC3339; empty = never
}

var (
	tokMu      sync.RWMutex
	tokens     = map[string]token{}
	tokLoaded  bool
	tokLoadErr error
)

// loadTokens reads tokens.json on first call. File missing → empty map,
// no error. File present but unparsable → tokLoadErr set, callers should
// refuse to proceed (fail-closed).
func loadTokens() {
	tokMu.Lock(); defer tokMu.Unlock()
	if tokLoaded { return }
	tokLoaded = true
	b, err := os.ReadFile(tokensFile)
	if err != nil {
		if !os.IsNotExist(err) { tokLoadErr = err }
		return
	}
	if err := json.Unmarshal(b, &tokens); err != nil {
		tokens = map[string]token{} // don't leak a half-parsed map
		tokLoadErr = err
	}
}

// tokensLoadStatus returns nil if tokens are loaded cleanly (including a
// missing file), non-nil if the file exists but failed to parse.
func tokensLoadStatus() error {
	loadTokens()
	tokMu.RLock(); defer tokMu.RUnlock()
	return tokLoadErr
}

// saveTokensLocked writes the current tokens map to disk atomically.
// Caller must hold tokMu (either read or write lock).
func saveTokensLocked() error {
	b, err := json.MarshalIndent(tokens, "", "  ")
	if err != nil { return err }
	tmp := tokensFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil { return err }
	return os.Rename(tmp, tokensFile)
}
func saveTokens() error {
	tokMu.RLock(); defer tokMu.RUnlock()
	return saveTokensLocked()
}

func genToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil { return "" }
	return "orbix_" + hex.EncodeToString(b)
}

type tokenRow struct {
	Token   string `json:"token"`
	Name    string `json:"name"`
	Created string `json:"created"`
	Expires string `json:"expires,omitempty"`
}

func tokensHandler(w http.ResponseWriter, r *http.Request) {
	loadTokens()
	switch r.Method {
	case "GET":
		var out []tokenRow
		tokMu.RLock()
		for k, v := range tokens {
			out = append(out, tokenRow{
				Token:   k[:12] + "..." + k[len(k)-4:],
				Name:    v.Name,
				Created: v.Created,
				Expires: v.Expires,
			})
		}
		tokMu.RUnlock()
		writeJSON(w, 200, out)
	case "POST":
		var in struct{ Name string `json:"name"` }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, 400, err.Error()); return
		}
		tk := genToken()
		if tk == "" { writeErr(w, 500, "rng failed"); return }
		tokMu.Lock()
		tokens[tk] = token{Name: in.Name, Created: time.Now().UTC().Format(time.RFC3339), Scope: "admin"}
		err := saveTokensLocked()
		tokMu.Unlock()
		if err != nil { writeErr(w, 500, err.Error()); return }
		// return full token once; user must save it
		writeJSON(w, 200, map[string]any{"token": tk, "name": in.Name, "note": "This is the only time the full token is shown. Save it now."})
	case "DELETE":
		prefix := strings.TrimPrefix(r.URL.Path, "/api/v1/tokens/")
		if prefix == "" || prefix == "tokens" { writeErr(w, 400, "need token id"); return }
		tokMu.Lock()
		for k := range tokens {
			if strings.HasPrefix(k, prefix) { delete(tokens, k) }
		}
		err := saveTokensLocked()
		tokMu.Unlock()
		if err != nil { writeErr(w, 500, err.Error()); return }
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		writeErr(w, 405, "GET/POST/DELETE")
	}
}

func init() { Register("/api/v1/tokens", tokensHandler); Register("/api/v1/tokens/", tokensHandler) }
