// File:    api_test.go
// Brief:   Unit tests for the admin HTTP API.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
)

type fakeBackend struct {
	status     []core.AppStatus
	lastAction string
	lastTask   string
	err        error
}

func (f *fakeBackend) Status() []core.AppStatus { return f.status }
func (f *fakeBackend) StartTask(name string) error {
	f.lastAction, f.lastTask = "start", name
	return f.err
}
func (f *fakeBackend) StopTask(name string) error {
	f.lastAction, f.lastTask = "stop", name
	return f.err
}
func (f *fakeBackend) RestartTask(name string) error {
	f.lastAction, f.lastTask = "restart", name
	return f.err
}
func (f *fakeBackend) Reload() error {
	f.lastAction = "reload"
	return f.err
}

func (f *fakeBackend) Tasks() []config.Task           { return nil }
func (f *fakeBackend) AddTask(t config.Task) error    { return f.err }
func (f *fakeBackend) UpdateTask(t config.Task) error { return f.err }
func (f *fakeBackend) SetTaskEnabled(name string, enabled bool) error {
	return f.err
}
func (f *fakeBackend) RemoveTask(name string) error { return f.err }
func (f *fakeBackend) Meta() MetaInfo               { return MetaInfo{Version: "test"} }

func postJSON(t *testing.T, h http.Handler, path, token string) envelope {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var body envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestStatusEndpoint(t *testing.T) {
	b := &fakeBackend{status: []core.AppStatus{{Name: "tg-bot", State: core.StateRunning, PID: 42}}}
	srv := NewServer("127.0.0.1:0", "", b)
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	var body envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.OK {
		t.Fatalf("expected ok response: %+v", body)
	}
	statuses, ok := body.Data.([]any)
	if !ok || len(statuses) != 1 {
		t.Fatalf("unexpected data: %+v", body.Data)
	}
}

func TestTaskEndpoints(t *testing.T) {
	b := &fakeBackend{}
	srv := NewServer("127.0.0.1:0", "", b).Handler

	if resp := postJSON(t, srv, "/api/start/tg-bot", ""); !resp.OK {
		t.Fatalf("start failed: %+v", resp)
	}
	if b.lastAction != "start" || b.lastTask != "tg-bot" {
		t.Fatalf("backend saw %s %q", b.lastAction, b.lastTask)
	}

	b.err = errors.New("unknown task \"nope\"")
	resp := postJSON(t, srv, "/api/restart/nope", "")
	if resp.OK || resp.Error == "" {
		t.Fatalf("expected error response, got %+v", resp)
	}
}

func TestReloadEndpoint(t *testing.T) {
	b := &fakeBackend{}
	srv := NewServer("127.0.0.1:0", "", b).Handler
	if resp := postJSON(t, srv, "/api/reload", ""); !resp.OK {
		t.Fatalf("reload failed: %+v", resp)
	}
	if b.lastAction != "reload" {
		t.Fatalf("backend saw %s", b.lastAction)
	}
}

func TestAuthRequired(t *testing.T) {
	b := &fakeBackend{}
	srv := NewServer("127.0.0.1:0", "secret", b).Handler

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request must be 401, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", "wrong"))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token must be 401, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token must pass, got %d", rec.Code)
	}
}
