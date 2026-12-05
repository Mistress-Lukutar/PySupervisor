// File:    tasks_test.go
// Brief:   Unit tests for task-configuration CRUD endpoints.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
)

// stubBackend implements every Backend method with call recording.
type stubBackend struct {
	status []core.AppStatus
	tasks  []config.Task

	addTaskArg      config.Task
	updateTaskArg   config.Task
	setEnabledName  string
	setEnabledValue bool
	enabledCalled   bool
	removeTaskName  string
	removed         bool
	reloadCalled    bool

	lastAction string
	lastTask   string
	err        error
}

func (s *stubBackend) Status() []core.AppStatus { return s.status }
func (s *stubBackend) StartTask(name string) error {
	s.lastAction, s.lastTask = "start", name
	return s.err
}
func (s *stubBackend) StopTask(name string) error {
	s.lastAction, s.lastTask = "stop", name
	return s.err
}
func (s *stubBackend) RestartTask(name string) error {
	s.lastAction, s.lastTask = "restart", name
	return s.err
}
func (s *stubBackend) Reload() error { s.reloadCalled = true; return s.err }

func (s *stubBackend) Tasks() []config.Task           { return s.tasks }
func (s *stubBackend) AddTask(t config.Task) error    { s.addTaskArg = t; return s.err }
func (s *stubBackend) UpdateTask(t config.Task) error { s.updateTaskArg = t; return s.err }
func (s *stubBackend) SetTaskEnabled(name string, enabled bool) error {
	s.setEnabledName, s.setEnabledValue, s.enabledCalled = name, enabled, true
	return s.err
}
func (s *stubBackend) RemoveTask(name string) error {
	s.removeTaskName, s.removed = name, true
	return s.err
}

func (s *stubBackend) Meta() MetaInfo { return MetaInfo{} }

// getJSON fires a GET request and returns the decoded envelope.
func getJSON(t *testing.T, h http.Handler, path string) envelope {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var body envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return body
}

// postJSONRaw fires a POST request with raw bytes body and returns the decoded envelope.
func postJSONRaw(t *testing.T, h http.Handler, path string, raw []byte) envelope {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var resp envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return resp
}

// postJSONBody fires a POST request with a JSON-encoded body and returns the decoded envelope.
func postJSONBody(t *testing.T, h http.Handler, path string, body any) envelope {
	t.Helper()
	var payload bytes.Buffer
	if err := json.NewEncoder(&payload).Encode(body); err != nil {
		t.Fatalf("encode body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &payload)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var resp envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return resp
}

// deleteJSON fires a DELETE request and returns the decoded envelope.
func deleteJSON(t *testing.T, h http.Handler, path string) envelope {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var resp envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return resp
}

func TestGetTasks(t *testing.T) {
	stub := &stubBackend{
		tasks: []config.Task{
			{
				Name:          "alpha",
				Path:          "C:\\apps\\alpha.py",
				Args:          []string{"--flag"},
				Enabled:       true,
				RestartDelay:  7 * time.Second,
				BackoffMult:   2.0,
				BackoffMax:    60 * time.Second,
				MaxRestarts:   3,
				RestartWindow: 5 * time.Minute,
				StableAfter:   time.Minute,
				Cooldown:      10 * time.Minute,
			},
		},
	}

	srv := NewServer("127.0.0.1:0", "", stub)
	resp := getJSON(t, srv.Handler, "/api/tasks")

	if !resp.OK {
		t.Fatalf("expected ok, got %+v", resp)
	}
	data, ok := resp.Data.([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("unexpected data: %+v", resp.Data)
	}

	dm := data[0].(map[string]any)
	if dm["name"] != "alpha" {
		t.Errorf("name = %q, want %q", dm["name"], "alpha")
	}
	if dm["path"] != "C:\\apps\\alpha.py" {
		t.Errorf("path = %q, want %q", dm["path"], "C:\\apps\\alpha.py")
	}
	if dm["enabled"] != true {
		t.Errorf("enabled = %v, want true", dm["enabled"])
	}
	rs, ok := dm["restart_delay_sec"].(float64)
	if !ok || rs != 7.0 {
		t.Errorf("restart_delay_sec = %v, want 7.0", dm["restart_delay_sec"])
	}
}

func TestGetTasksRegression(t *testing.T) {
	stub := &stubBackend{
		status: []core.AppStatus{{Name: "tg-bot", State: core.StateRunning, PID: 42}},
	}
	srv := NewServer("127.0.0.1:0", "", stub)
	resp := getJSON(t, srv.Handler, "/api/status")
	if !resp.OK {
		t.Fatalf("expected ok, got %+v", resp)
	}
}

func TestAddTaskValid(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	body := TaskConfig{
		Name:             "my-task",
		Path:             "C:\\apps\\task.py",
		Args:             []string{"--verbose"},
		Cwd:              "C:\\apps",
		Enabled:          true,
		RestartDelaySec:  7.0,
		BackoffMult:      2.0,
		BackoffMaxSec:    60.0,
		MaxRestarts:      5,
		RestartWindowSec: 300.0,
		StableAfterSec:   60.0,
		CooldownSec:      600.0,
	}

	resp := postJSONBody(t, srv.Handler, "/api/tasks", body)
	if !resp.OK {
		t.Fatalf("expected ok, got %+v", resp)
	}

	arg := stub.addTaskArg
	if arg.Name != "my-task" {
		t.Errorf("Name = %q, want %q", arg.Name, "my-task")
	}
	if arg.Path != "C:\\apps\\task.py" {
		t.Errorf("Path = %q, want %q", arg.Path, "C:\\apps\\task.py")
	}
	if len(arg.Args) != 1 || arg.Args[0] != "--verbose" {
		t.Errorf("Args = %v, want [--verbose]", arg.Args)
	}
	if arg.Cwd != "C:\\apps" {
		t.Errorf("Cwd = %q, want %q", arg.Cwd, "C:\\apps")
	}
	if arg.RestartDelay != 7*time.Second {
		t.Errorf("RestartDelay = %v, want %v", arg.RestartDelay, 7*time.Second)
	}
}

func TestAddTaskEmptyName(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	resp := postJSONBody(t, srv.Handler, "/api/tasks", TaskConfig{Path: "C:\\app.py"})
	if resp.OK {
		t.Fatalf("expected error for empty name")
	}
	if stub.addTaskArg.Name != "" {
		t.Errorf("AddTask was called with Name=%q", stub.addTaskArg.Name)
	}
}

func TestAddTaskEmptyPath(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	resp := postJSONBody(t, srv.Handler, "/api/tasks", TaskConfig{Name: "x"})
	if resp.OK {
		t.Fatalf("expected error for empty path")
	}
	if stub.addTaskArg.Name != "" {
		t.Errorf("AddTask was called with Name=%q", stub.addTaskArg.Name)
	}
}

func TestAddTaskInvalidJSON(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	resp := postJSONRaw(t, srv.Handler, "/api/tasks", []byte("{bad json"))
	if resp.OK {
		t.Fatalf("expected error for invalid JSON")
	}
	if stub.addTaskArg.Name != "" {
		t.Errorf("AddTask was called unexpectedly")
	}
}

func TestSetTaskEnabled(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	resp := postJSONBody(t, srv.Handler, "/api/task/my-task/enabled", map[string]bool{"enabled": false})
	if !resp.OK {
		t.Fatalf("expected ok, got %+v", resp)
	}
	if stub.setEnabledName != "my-task" {
		t.Errorf("SetTaskEnabled name = %q, want %q", stub.setEnabledName, "my-task")
	}
	if stub.setEnabledValue != false {
		t.Errorf("SetTaskEnabled value = %v, want false", stub.setEnabledValue)
	}
}

func TestSetTaskEnabledMalformedBody(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	resp := postJSONRaw(t, srv.Handler, "/api/task/my-task/enabled", []byte("{not json}"))
	if resp.OK {
		t.Fatalf("expected error for malformed body")
	}
	if stub.enabledCalled {
		t.Errorf("SetTaskEnabled was called unexpectedly")
	}
}

func TestUpdateTask(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	body := TaskConfig{
		Name:            "other-name",
		Path:            "C:\\apps\\updated.py",
		RestartDelaySec: 10.0,
	}

	resp := postJSONBody(t, srv.Handler, "/api/task/my-task", body)
	if !resp.OK {
		t.Fatalf("expected ok, got %+v", resp)
	}

	arg := stub.updateTaskArg
	if arg.Name != "my-task" {
		t.Errorf("Name = %q, want 'my-task' (forced from path)", arg.Name)
	}
	if arg.Path != "C:\\apps\\updated.py" {
		t.Errorf("Path = %q, want %q", arg.Path, "C:\\apps\\updated.py")
	}
}

func TestRemoveTask(t *testing.T) {
	stub := &stubBackend{}
	srv := NewServer("127.0.0.1:0", "", stub)

	resp := deleteJSON(t, srv.Handler, "/api/task/my-task")
	if !resp.OK {
		t.Fatalf("expected ok, got %+v", resp)
	}
	if stub.removeTaskName != "my-task" {
		t.Errorf("RemoveTask name = %q, want %q", stub.removeTaskName, "my-task")
	}
}
