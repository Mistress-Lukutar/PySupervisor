// File:    webui.go
// Brief:   Embedded single-file web dashboard for PySupervisor admin UI.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.1

// Package webui serves the embedded PySupervisor dashboard as a static HTML page.
package webui

import (
	_ "embed"
	"net/http"
)

//go:embed static/index.html
var indexHTML []byte

//go:embed static/favicon.svg
var faviconSVG []byte

// Handler serves the embedded dashboard page at the root path.
func Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	}
}

// FaviconHandler serves the embedded SVG favicon.
func FaviconHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(faviconSVG)
	}
}
