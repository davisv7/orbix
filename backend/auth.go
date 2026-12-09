// Bearer-token auth for /api/v1/*.
//
// Bootstrap behavior: while tokens.json is empty, the API is open so a
// fresh install can be configured. The moment the first token is minted,
// enforcement kicks in on every subsequent request.
//
// Always-open endpoints:
//   /api/v1/health          -- liveness probe / "is the box alive"
//   /api/v1/tokens  (POST)  -- only while bootstrap mode is active
//
// Accepted token locations:
//   Authorization: Bearer <tok>
//   X-Orbix-Token: <tok>
//   ?token=<tok>            -- for curl one-liners; last resort, logged
package main

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// openPaths are exact matches that bypass auth entirely.
var openPaths = map[string]bool{
	"/api/v1/health": true,
}

// tokenFromRequest pulls the bearer token out of the three accepted carriers.
func tokenFromRequest(r *http.Request) string {
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(a, "Bearer "))
	}
	if t := r.Header.Get("X-Orbix-Token"); t != "" {
		return strings.TrimSpace(t)
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

// isValidToken checks the presented token against the stored set in
// constant time. Returns true on match.
func isValidToken(presented string) bool {
	if presented == "" { return false }
	loadTokens()
	tokMu.RLock(); defer tokMu.RUnlock()
	for k := range tokens {
		if subtle.ConstantTimeCompare([]byte(presented), []byte(k)) == 1 {
			return true
		}
	}
	return false
}

// bootstrapMode reports whether we're in "no tokens configured yet" state.
// In that state, the API is open so the user can create their first token.
func bootstrapMode() bool {
	loadTokens()
	tokMu.RLock(); defer tokMu.RUnlock()
	return len(tokens) == 0
}

func requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only guard /api/ paths; static web assets served by the file
		// server pass through untouched (the UI must load before the user
		// can paste a token into it).
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r); return
		}
		if openPaths[r.URL.Path] {
			next.ServeHTTP(w, r); return
		}
		if bootstrapMode() {
			// Fresh install: anonymous access until first token exists.
			w.Header().Set("X-Orbix-Auth", "bootstrap")
			next.ServeHTTP(w, r); return
		}
		if isValidToken(tokenFromRequest(r)) {
			next.ServeHTTP(w, r); return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="orbix"`)
		writeErr(w, 401, "missing or invalid API token")
	})
}
