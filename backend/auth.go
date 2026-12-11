// Credential middleware for /api/v1/*, plus the password-login flow that
// mints session tokens.
//
// Carriers (checked in order):
//   Cookie: orbix_session=<token>    -- set by POST /api/v1/auth/login
//   Authorization: Bearer <token>    -- for scripts
//   X-Orbix-Token: <token>           -- for scripts
//
// Open paths (no credential required):
//   /api/v1/health            -- liveness probe
//   /api/v1/auth/login        -- password → session cookie
//   /api/v1/auth/logout       -- idempotent
//
// Session tokens live in the same tokens.json as script tokens; the only
// distinction is a non-empty Expires field. Expired session tokens are
// swept out on auth check.
package main

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const (
	sessionCookie = "orbix_session"
	sessionMaxAge = 48 * 3600 // seconds
)

var openPaths = map[string]bool{
	"/api/v1/health":      true,
	"/api/v1/auth/login":  true,
	"/api/v1/auth/logout": true,
}

func tokenFromRequest(r *http.Request) string {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		return c.Value
	}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(a, "Bearer "))
	}
	return strings.TrimSpace(r.Header.Get("X-Orbix-Token"))
}

// isValidToken does a constant-time match AND an expiry check. Expired
// hits are evicted from the map as a side effect.
func isValidToken(presented string) bool {
	if presented == "" { return false }
	loadTokens()
	tokMu.Lock(); defer tokMu.Unlock()
	for k, tk := range tokens {
		if subtle.ConstantTimeCompare([]byte(presented), []byte(k)) != 1 {
			continue
		}
		if tk.Expires != "" {
			exp, err := time.Parse(time.RFC3339, tk.Expires)
			if err != nil || time.Now().After(exp) {
				delete(tokens, k)
				_ = saveTokensLocked()
				return false
			}
		}
		return true
	}
	return false
}

func requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Static web assets pass straight through (the UI must load so
		// the user can see the login page).
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r); return
		}
		if openPaths[r.URL.Path] {
			next.ServeHTTP(w, r); return
		}
		if err := tokensLoadStatus(); err != nil {
			writeErr(w, 503, "token store unreadable; check /data/hacks/etc/tokens.json")
			return
		}
		if isValidToken(tokenFromRequest(r)) {
			next.ServeHTTP(w, r); return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="orbix"`)
		writeErr(w, 401, "login required")
	})
}

// POST /api/v1/auth/login  {password}
// Verifies md5(password) against the admin hash in auth.txt, mints a
// session token with a 48h expiry, returns it in an HttpOnly cookie.
func loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Password string `json:"password"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if in.Password == "" { writeErr(w, 400, "password required"); return }

	stored, err := readGoaheadAuthHash()
	if err != nil { writeErr(w, 500, err.Error()); return }

	sum := md5.Sum([]byte(in.Password))
	presented := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(presented), []byte(stored)) != 1 {
		writeErr(w, 401, "incorrect password")
		return
	}

	tk := genToken()
	if tk == "" { writeErr(w, 500, "rng failed"); return }
	now := time.Now().UTC()
	tokMu.Lock()
	tokens[tk] = token{
		Name:    "web session " + now.Format("2006-01-02 15:04"),
		Created: now.Format(time.RFC3339),
		Scope:   "admin",
		Expires: now.Add(sessionMaxAge * time.Second).Format(time.RFC3339),
	}
	err = saveTokensLocked()
	tokMu.Unlock()
	if err != nil { writeErr(w, 500, err.Error()); return }

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    tk,
		Path:     "/",
		MaxAge:   sessionMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, 200, map[string]any{"ok": true})
}

// clearSessionCookie writes a Max-Age=-1 cookie so the browser drops
// its copy. Callers also need to delete the server-side token entry.
func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func init() {
	Register("/api/v1/auth/login", loginHandler)
}
