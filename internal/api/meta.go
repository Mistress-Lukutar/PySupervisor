// File:    meta.go
// Brief:   GET /api/meta endpoint — service identity and environment info.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package api

import "net/http"

// MetaInfo is the identity/environment payload served by GET /api/meta.
type MetaInfo struct {
	// Version of PySupervisor running this instance.
	Version string `json:"version"`
	// ConfigPath is the absolute path of the TOML config file in use.
	ConfigPath string `json:"config_path"`
	// LogDir is the directory where supervisor and task logs are written.
	LogDir string `json:"log_dir"`
	// APIAddr is the loopback address the admin HTTP server listens on.
	APIAddr string `json:"api_addr"`
	// BootMode records how this instance was started (service or console).
	BootMode string `json:"boot_mode"`
}

// handleMeta returns an http.HandlerFunc for GET /api/meta that delegates to
// backend.Meta() and writes the result as JSON.
func handleMeta(backend Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, envelope{OK: true, Data: backend.Meta()})
	}
}
