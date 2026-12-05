// File:    api.go
// Brief:   Loopback admin HTTP API used by both the CLI and the web panel.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.5

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
	"pysupervisor/internal/webui"
)

// Backend is the control surface the API exposes over HTTP.
type Backend interface {
	Status() []core.AppStatus
	StartTask(name string) error
	StopTask(name string) error
	RestartTask(name string) error
	Reload() error

	Tasks() []config.Task
	AddTask(t config.Task) error
	UpdateTask(t config.Task) error
	SetTaskEnabled(name string, enabled bool) error
	RemoveTask(name string) error

	Meta() MetaInfo
}

// envelope is the uniform JSON response shape.
type envelope struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Data  any    `json:"data,omitempty"`
}

// NewServer builds the admin HTTP server bound to the given loopback addr.
// When token is non-empty, every request must carry
// "Authorization: Bearer <token>".
func NewServer(addr, token string, backend Backend) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, envelope{OK: true, Data: backend.Status()})
	})
	mux.HandleFunc("POST /api/start/{name}", func(w http.ResponseWriter, r *http.Request) {
		taskAction(w, r, backend.StartTask)
	})
	mux.HandleFunc("POST /api/stop/{name}", func(w http.ResponseWriter, r *http.Request) {
		taskAction(w, r, backend.StopTask)
	})
	mux.HandleFunc("POST /api/restart/{name}", func(w http.ResponseWriter, r *http.Request) {
		taskAction(w, r, backend.RestartTask)
	})
	mux.HandleFunc("POST /api/reload", func(w http.ResponseWriter, r *http.Request) {
		if err := backend.Reload(); err != nil {
			writeJSON(w, envelope{OK: false, Error: err.Error()})
			return
		}
		writeJSON(w, envelope{OK: true})
	})

	mux.HandleFunc("GET /api/tasks", handleGetTasks(backend))
	mux.HandleFunc("POST /api/tasks", handleAddTask(backend))
	mux.HandleFunc("POST /api/task/{name}", handleUpdateTask(backend))
	mux.HandleFunc("POST /api/task/{name}/enabled", handleSetTaskEnabled(backend))
	mux.HandleFunc("DELETE /api/task/{name}", handleRemoveTask(backend))

	mux.HandleFunc("GET /api/meta", handleMeta(backend))
	mux.HandleFunc("GET /api/logs/{name}", handleLogs(backend))

	// Embedded dashboard serves at the root path.
	mux.HandleFunc("GET /{$}", webui.Handler())
	mux.HandleFunc("GET /favicon.svg", webui.FaviconHandler())

	handler := http.Handler(mux)
	if token != "" {
		handler = withAuth(mux, token)
	} else {
		handler = withOriginGuard(mux)
	}
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
}

// taskAction runs a name-parameterized action and writes the response.
func taskAction(w http.ResponseWriter, r *http.Request, action func(string) error) {
	name := r.PathValue("name")
	if err := action(name); err != nil {
		writeJSON(w, envelope{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, envelope{OK: true})
}

// withAuth wraps the mux with bearer-token validation.
func withAuth(next http.Handler, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := r.Header.Get("Authorization") == fmt.Sprintf("Bearer %s", token)
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSONStatus(w, http.StatusUnauthorized, envelope{OK: false, Error: "missing or invalid bearer token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// withOriginGuard rejects cross-site browser requests on mutating
// methods. Without it, any web page open in the user's browser could
// fire state-changing POSTs at the loopback API (CSRF) when no bearer
// token is configured. Non-browser clients (CLI, curl) send neither
// header and are unaffected.
func withOriginGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST", "PUT", "PATCH", "DELETE":
			sfs := r.Header.Get("Sec-Fetch-Site")
			if sfs != "" && sfs != "same-origin" && sfs != "none" {
				writeJSONStatus(w, http.StatusForbidden, envelope{OK: false, Error: "cross-site browser request rejected"})
				return
			}
			origin := r.Header.Get("Origin")
			if origin != "" && origin != "http://"+r.Host {
				writeJSONStatus(w, http.StatusForbidden, envelope{OK: false, Error: "cross-site browser request rejected"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, body envelope) {
	writeJSONStatus(w, http.StatusOK, body)
}

func writeJSONStatus(w http.ResponseWriter, status int, body envelope) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
