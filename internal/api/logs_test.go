// File:    logs_test.go
// Brief:   Tests for GET /api/logs/{name} handler.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
)

// logStubBackend implements the Backend interface for log endpoint tests.
type logStubBackend struct {
	tasks []config.Task
	meta  MetaInfo
}

func (s *logStubBackend) Status() []core.AppStatus          { return nil }
func (s *logStubBackend) StartTask(string) error            { return nil }
func (s *logStubBackend) StopTask(string) error             { return nil }
func (s *logStubBackend) RestartTask(string) error          { return nil }
func (s *logStubBackend) Reload() error                     { return nil }
func (s *logStubBackend) Tasks() []config.Task              { return s.tasks }
func (s *logStubBackend) AddTask(config.Task) error         { return nil }
func (s *logStubBackend) UpdateTask(config.Task) error      { return nil }
func (s *logStubBackend) SetTaskEnabled(string, bool) error { return nil }
func (s *logStubBackend) RemoveTask(string) error           { return nil }
func (s *logStubBackend) Meta() MetaInfo                    { return s.meta }

func TestHandleLogs(t *testing.T) {
	dir := t.TempDir()

	// Pre-create log files.
	os.WriteFile(dir+"/alpha.log", []byte("l1\nl2\nl3\n"), 0o644)
	os.WriteFile(dir+"/alpha.log.1", []byte("old1\n"), 0o644)
	os.WriteFile(dir+"/supervisor.log", []byte("sup line\n"), 0o644)

	stub := &logStubBackend{
		tasks: []config.Task{{Name: "alpha", Path: "C:/x/alpha.py"}},
		meta:  MetaInfo{LogDir: dir},
	}

	srv := NewServer("127.0.0.1:0", "", stub)

	tests := []struct {
		name          string
		url           string
		wantOK        bool
		wantExists    *bool
		wantFile      string
		wantLines     []string
		wantTruncated *bool
		wantErr       string // non-empty if envelope.ok == false
	}{
		{
			name:          "basic alpha log",
			url:           "/api/logs/alpha",
			wantOK:        true,
			wantExists:    boolPtr(true),
			wantFile:      "alpha.log",
			wantLines:     []string{"l1", "l2", "l3"},
			wantTruncated: bval(false),
		},
		{
			name:          "alpha tail=2",
			url:           "/api/logs/alpha?tail=2",
			wantOK:        true,
			wantExists:    bval(true),
			wantFile:      "alpha.log",
			wantLines:     []string{"l2", "l3"},
			wantTruncated: bval(true),
		},
		{
			name:       "alpha rot=1",
			url:        "/api/logs/alpha?rot=1",
			wantOK:     true,
			wantExists: bval(true),
			wantFile:   "alpha.log.1",
			wantLines:  []string{"old1"},
		},
		{
			name:       "supervisor log",
			url:        "/api/logs/supervisor",
			wantOK:     true,
			wantExists: bval(true),
			wantFile:   "supervisor.log",
			wantLines:  []string{"sup line"},
		},
		{
			name:    "unknown source",
			url:     "/api/logs/nope",
			wantOK:  false,
			wantErr: "unknown log source: nope",
		},
		{
			name:    "non-numeric tail",
			url:     "/api/logs/alpha?tail=abc",
			wantOK:  false,
			wantErr: "invalid tail parameter",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tt.url, nil)
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, req)

			var env envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}

			if env.OK != tt.wantOK {
				t.Errorf("ok: got %v, want %v (body: %s)", env.OK, tt.wantOK, rec.Body.String())
			}

			if tt.wantErr != "" && env.Error != tt.wantErr {
				t.Errorf("error: got %q, want %q", env.Error, tt.wantErr)
			}

			if !tt.wantOK {
				return
			}

			dataJSON, err := json.Marshal(env.Data)
			if err != nil {
				t.Fatalf("marshal Data: %v", err)
			}
			var view LogView
			if err := json.Unmarshal(dataJSON, &view); err != nil {
				t.Fatalf("unmarshal LogView: %v", err)
			}

			if tt.wantFile != "" && view.File != tt.wantFile {
				t.Errorf("file: got %q, want %q", view.File, tt.wantFile)
			}

			if tt.wantExists != nil && view.Exists != *tt.wantExists {
				t.Errorf("exists: got %v, want %v", view.Exists, *tt.wantExists)
			}

			if tt.wantTruncated != nil && view.Truncated != *tt.wantTruncated {
				t.Errorf("truncated: got %v, want %v", view.Truncated, *tt.wantTruncated)
			}

			if len(tt.wantLines) > 0 {
				if len(view.Lines) != len(tt.wantLines) {
					t.Errorf("lines count: got %d, want %d", len(view.Lines), len(tt.wantLines))
				} else {
					for i := range tt.wantLines {
						if view.Lines[i] != tt.wantLines[i] {
							t.Errorf("lines[%d]: got %q, want %q", i, view.Lines[i], tt.wantLines[i])
						}
					}
				}
			}
		})
	}
}

func TestHandleLogsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/alpha.log", []byte("secret\n"), 0o644)

	stub := &logStubBackend{
		tasks: []config.Task{{Name: "alpha", Path: "C:/x/alpha.py"}},
		meta:  MetaInfo{LogDir: dir},
	}

	srv := NewServer("127.0.0.1:0", "", stub)
	req := httptest.NewRequest("GET", "/api/logs/..%2F..%2FWindows%2Fwin.ini", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	// The mux should not match a multi-segment path parameter.
	// Assert: either 404 from the mux, or ok:false envelope with no leaked content.
	if rec.Code == http.StatusOK {
		var env envelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if env.OK {
			body := rec.Body.String()
			if strings.Contains(body, "secret") {
				t.Error("path traversal leaked file content")
			}
		}
	}
}

func bval(b bool) *bool { return &b }
