// File:    logs.go
// Brief:   GET /api/logs/{name} — view supervisor or task log files.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"pysupervisor/internal/logw"
)

// LogView is the JSON payload served by GET /api/logs/{name}.
type LogView struct {
	Name      string   `json:"name"`
	File      string   `json:"file"` // base name of the file actually read
	Exists    bool     `json:"exists"`
	Truncated bool     `json:"truncated"`
	Lines     []string `json:"lines"` // never nil
}

// handleLogs returns an http.HandlerFunc for GET /api/logs/{name} that reads
// a supervisor or task log file and serves its tail as JSON.
func handleLogs(backend Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		meta := backend.Meta()

		tail, ok := parseIntParam(r.URL.Query().Get("tail"), 200, 1, 2000, "tail", w)
		if !ok {
			return
		}
		rot, ok := parseIntParam(r.URL.Query().Get("rot"), 0, 0, 10, "rot", w)
		if !ok {
			return
		}

		var base string
		if name == "supervisor" {
			base = "supervisor.log"
		} else {
			tasks := backend.Tasks()
			found := false
			for _, t := range tasks {
				if t.Name == name {
					base = name + ".log"
					found = true
					break
				}
			}
			if !found {
				writeJSON(w, envelope{OK: false, Error: fmt.Sprintf("unknown log source: %s", name)})
				return
			}
		}

		path := filepath.Join(meta.LogDir, base)
		var fileBase string
		if rot > 0 {
			path = path + "." + strconv.Itoa(rot)
		}
		fileBase = filepath.Base(path)

		lines, truncated, err := logw.TailFile(path, tail)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeJSON(w, envelope{OK: true, Data: LogView{
					Name:  name,
					File:  fileBase,
					Lines: []string{},
				}})
				return
			}
			writeJSON(w, envelope{OK: false, Error: err.Error()})
			return
		}

		writeJSON(w, envelope{OK: true, Data: LogView{
			Name:      name,
			File:      fileBase,
			Exists:    true,
			Truncated: truncated,
			Lines:     lines,
		}})
	}
}

// parseIntParam parses a query parameter as an int. When raw is empty returns
// the default value. On parse failure returns (0, false) and writes an error
// envelope. On out-of-range values clamps silently to [lo, hi].
func parseIntParam(raw string, def, lo, hi int, paramName string, w http.ResponseWriter) (int, bool) {
	if raw == "" {
		return def, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		writeJSON(w, envelope{OK: false, Error: fmt.Sprintf("invalid %s parameter", paramName)})
		return 0, false
	}
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	return v, true
}
