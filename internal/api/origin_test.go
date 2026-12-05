// File:    origin_test.go
// Brief:   CSRF origin-guard tests for the loopback admin API.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
)

// metaStubBackend is a minimal Backend that always returns ok:true.
type metaStubBackend struct{}

func (metaStubBackend) Status() []core.AppStatus          { return nil }
func (metaStubBackend) StartTask(string) error            { return nil }
func (metaStubBackend) StopTask(string) error             { return nil }
func (metaStubBackend) RestartTask(string) error          { return nil }
func (metaStubBackend) Reload() error                     { return nil }
func (metaStubBackend) Tasks() []config.Task              { return nil }
func (metaStubBackend) AddTask(config.Task) error         { return nil }
func (metaStubBackend) UpdateTask(config.Task) error      { return nil }
func (metaStubBackend) SetTaskEnabled(string, bool) error { return nil }
func (metaStubBackend) RemoveTask(string) error           { return nil }
func (metaStubBackend) Meta() MetaInfo                    { return MetaInfo{} }

// newTestServer builds a server with the given token and stub backend.
func newTestServer(token string) *http.Server {
	return NewServer("127.0.0.1:0", token, metaStubBackend{})
}

func TestOriginGuard(t *testing.T) {
	srv := newTestServer("") // no token -> origin guard active
	handler := srv.Handler

	type want struct {
		status int
		ok     *bool // nil means don't check envelope.ok
	}
	cases := []struct {
		name    string
		method  string
		url     string
		headers map[string]string
		want    want
	}{
		{
			name:   "POST Sec-Fetch-Site cross-site -> 403",
			method: http.MethodPost,
			headers: map[string]string{
				"Sec-Fetch-Site": "cross-site",
			},
			want: want{status: http.StatusForbidden, ok: boolPtr(false)},
		},
		{
			name:   "POST Sec-Fetch-Site same-origin -> pass",
			method: http.MethodPost,
			headers: map[string]string{
				"Sec-Fetch-Site": "same-origin",
			},
			want: want{status: http.StatusOK, ok: boolPtr(true)},
		},
		{
			name:   "POST Sec-Fetch-Site none -> pass",
			method: http.MethodPost,
			headers: map[string]string{
				"Sec-Fetch-Site": "none",
			},
			want: want{status: http.StatusOK, ok: boolPtr(true)},
		},
		{
			name:    "POST no Sec-Fetch-Site and no Origin -> pass (CLI/curl)",
			method:  http.MethodPost,
			headers: map[string]string{},
			want:    want{status: http.StatusOK, ok: boolPtr(true)},
		},
		{
			name:   "POST Origin evil -> 403",
			method: http.MethodPost,
			headers: map[string]string{
				"Origin": "http://evil.example",
			},
			want: want{status: http.StatusForbidden, ok: boolPtr(false)},
		},
		{
			name:   "POST Origin same-origin -> pass",
			method: http.MethodPost,
			headers: map[string]string{
				"Origin": "http://example.com",
			},
			want: want{status: http.StatusOK, ok: boolPtr(true)},
		},
		{
			name:   "GET Sec-Fetch-Site cross-site -> pass (read-only)",
			method: http.MethodGet,
			url:    "/api/status",
			headers: map[string]string{
				"Sec-Fetch-Site": "cross-site",
			},
			want: want{status: http.StatusOK, ok: boolPtr(true)},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url := tc.url
			if url == "" {
				url = "/api/start/foo"
			}
			req := httptest.NewRequest(tc.method, url, nil)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.want.status {
				t.Fatalf("status: got %d, want %d", rec.Code, tc.want.status)
			}
			if tc.want.ok != nil {
				var body envelope
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if body.OK != *tc.want.ok {
					t.Fatalf("envelope.ok: got %v, want %v", body.OK, *tc.want.ok)
				}
			}
		})
	}
}

func TestOriginGuardWithToken(t *testing.T) {
	srv := newTestServer("t") // token set -> auth path, origin guard skipped
	handler := srv.Handler

	t.Run("POST cross-site with correct auth -> pass (guard not applied)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/start/foo", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.Header.Set("Authorization", "Bearer t")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 with correct auth, got %d", rec.Code)
		}
	})

	t.Run("POST cross-site with wrong auth -> 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/start/foo", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.Header.Set("Authorization", "Bearer wrong")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 with wrong token, got %d", rec.Code)
		}
	})
}

func boolPtr(b bool) *bool { return &b }
