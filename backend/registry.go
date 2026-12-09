// Endpoint registration glue. Each feature file calls Register(prefix,
// handler) in its init() to add routes to the main mux. Keeps main()
// stable as we add pages.
package main

import "net/http"

type registration struct {
	Path    string
	Handler http.HandlerFunc
}

var registrations []registration

func Register(path string, h http.HandlerFunc) {
	registrations = append(registrations, registration{path, h})
}

func applyRegistrations(mux *http.ServeMux) {
	for _, r := range registrations {
		mux.HandleFunc(r.Path, r.Handler)
	}
}
