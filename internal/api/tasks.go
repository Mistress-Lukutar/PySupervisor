// File:    tasks.go
// Brief:   Task-configuration DTO, converters and HTTP handlers.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.1

package api

import (
	"encoding/json"
	"net/http"
	"time"

	"pysupervisor/internal/config"
)

// TaskConfig is the JSON wire representation of a task configuration block.
// Duration fields are expressed as float64 seconds for REST convenience;
// Args may be omitted when empty (zero-length slice on the wire).
type TaskConfig struct {
	Name             string   `json:"name"`
	Path             string   `json:"path"`
	Args             []string `json:"args,omitempty"`
	Cwd              string   `json:"cwd,omitempty"`
	Interpreter      string   `json:"interpreter,omitempty"`
	Enabled          bool     `json:"enabled"`
	StartDelaySec    float64  `json:"start_delay_sec"`
	RestartDelaySec  float64  `json:"restart_delay_sec"`
	BackoffMult      float64  `json:"restart_backoff_mult"`
	BackoffMaxSec    float64  `json:"restart_max_delay_sec"`
	MaxRestarts      int      `json:"max_restarts"`
	RestartWindowSec float64  `json:"restart_window_sec"`
	StableAfterSec   float64  `json:"stable_after_sec"`
	CooldownSec      float64  `json:"cooldown_sec"`
}

// newTaskConfig converts a config.Task into a TaskConfig wire DTO.
// Duration fields are serialised as seconds (float64).
func newTaskConfig(t *config.Task) TaskConfig {
	return TaskConfig{
		Name:             t.Name,
		Path:             t.Path,
		Args:             t.Args,
		Cwd:              t.Cwd,
		Interpreter:      t.Interpreter,
		Enabled:          t.Enabled,
		StartDelaySec:    t.StartDelay.Seconds(),
		RestartDelaySec:  t.RestartDelay.Seconds(),
		BackoffMult:      t.BackoffMult,
		BackoffMaxSec:    t.BackoffMax.Seconds(),
		MaxRestarts:      t.MaxRestarts,
		RestartWindowSec: t.RestartWindow.Seconds(),
		StableAfterSec:   t.StableAfter.Seconds(),
		CooldownSec:      t.Cooldown.Seconds(),
	}
}

// toConfigTask converts a TaskConfig wire DTO back into a config.Task.
// When Args is nil on the DTO, an empty slice is produced (no omission).
func (c TaskConfig) toConfigTask() config.Task {
	args := c.Args
	if args == nil {
		args = []string{}
	}
	return config.Task{
		Name:          c.Name,
		Path:          c.Path,
		Args:          args,
		Cwd:           c.Cwd,
		Interpreter:   c.Interpreter,
		Enabled:       c.Enabled,
		StartDelay:    time.Duration(c.StartDelaySec * float64(time.Second)),
		RestartDelay:  time.Duration(c.RestartDelaySec * float64(time.Second)),
		BackoffMult:   c.BackoffMult,
		BackoffMax:    time.Duration(c.BackoffMaxSec * float64(time.Second)),
		MaxRestarts:   c.MaxRestarts,
		RestartWindow: time.Duration(c.RestartWindowSec * float64(time.Second)),
		StableAfter:   time.Duration(c.StableAfterSec * float64(time.Second)),
		Cooldown:      time.Duration(c.CooldownSec * float64(time.Second)),
	}
}

// handleGetTasks is the HTTP handler for GET /api/tasks.
func handleGetTasks(backend Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tasks := backend.Tasks()
		out := make([]TaskConfig, 0, len(tasks))
		for i := range tasks {
			out = append(out, newTaskConfig(&tasks[i]))
		}
		writeJSON(w, envelope{OK: true, Data: out})
	}
}

// handleAddTask is the HTTP handler for POST /api/tasks.
func handleAddTask(backend Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c TaskConfig
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&c); err != nil {
			writeJSON(w, envelope{OK: false, Error: "invalid JSON body: " + err.Error()})
			return
		}
		if c.Name == "" {
			writeJSON(w, envelope{OK: false, Error: "name is required"})
			return
		}
		if c.Path == "" {
			writeJSON(w, envelope{OK: false, Error: "path is required"})
			return
		}
		if err := backend.AddTask(c.toConfigTask()); err != nil {
			writeJSON(w, envelope{OK: false, Error: err.Error()})
			return
		}
		writeJSON(w, envelope{OK: true})
	}
}

// handleUpdateTask is the HTTP handler for POST /api/task/{name}.
func handleUpdateTask(backend Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c TaskConfig
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&c); err != nil {
			writeJSON(w, envelope{OK: false, Error: "invalid JSON body: " + err.Error()})
			return
		}
		c.Name = r.PathValue("name")
		if err := backend.UpdateTask(c.toConfigTask()); err != nil {
			writeJSON(w, envelope{OK: false, Error: err.Error()})
			return
		}
		writeJSON(w, envelope{OK: true})
	}
}

// handleSetTaskEnabled is the HTTP handler for POST /api/task/{name}/enabled.
func handleSetTaskEnabled(backend Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			writeJSON(w, envelope{OK: false, Error: "invalid JSON body: " + err.Error()})
			return
		}
		name := r.PathValue("name")
		if err := backend.SetTaskEnabled(name, body.Enabled); err != nil {
			writeJSON(w, envelope{OK: false, Error: err.Error()})
			return
		}
		writeJSON(w, envelope{OK: true})
	}
}

// handleRemoveTask is the HTTP handler for DELETE /api/task/{name}.
func handleRemoveTask(backend Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if err := backend.RemoveTask(name); err != nil {
			writeJSON(w, envelope{OK: false, Error: err.Error()})
			return
		}
		writeJSON(w, envelope{OK: true})
	}
}
