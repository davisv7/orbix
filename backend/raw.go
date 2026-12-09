// Generic /api/v1/raw/action/<name> and /api/v1/raw/goform/<name> passthrough
// to the internal goahead client. Lets the UI call any of the 164 stock
// endpoints during migration without a new orbix handler per endpoint.
// Promoted (first-class) endpoints live elsewhere in the package.
package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

func rawPassthru(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/raw/")
	if rest == "" { writeErr(w, 400, "missing path"); return }
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) != 2 || (parts[0] != "action" && parts[0] != "goform") {
		writeErr(w, 400, "expected raw/action/<name> or raw/goform/<name>")
		return
	}
	path := "/" + parts[0] + "/" + parts[1]
	var body any
	if r.Method == "POST" {
		b, _ := io.ReadAll(r.Body)
		if len(b) > 0 {
			if err := json.Unmarshal(b, &body); err != nil {
				writeErr(w, 400, "body not JSON: " + err.Error()); return
			}
		}
	}
	var resp any
	if err := gaCall(path, body, &resp); err != nil {
		writeErr(w, 502, err.Error()); return
	}
	writeJSON(w, 200, resp)
}

func init() {
	Register("/api/v1/raw/", rawPassthru)
}
