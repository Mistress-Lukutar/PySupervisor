// File:    webui_test.go
// Brief:   Unit tests for the embedded web dashboard handler.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.1

package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	h := Handler()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	ct := rec.Header().Get("Content-Type")
	if ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q; want %q", ct, "text/html; charset=utf-8")
	}

	cc := rec.Header().Get("Cache-Control")
	if cc != "no-store" {
		t.Errorf("Cache-Control = %q; want %q", cc, "no-store")
	}

	body := rec.Body.String()
	if len(body) == 0 {
		t.Fatal("response body is empty")
	}

	if !strings.Contains(body, "<script") {
		t.Error("body missing <script> tag")
	}

	if !strings.Contains(body, `rel="icon"`) {
		t.Error("body missing favicon <link rel=icon> tag")
	}
}

func TestFaviconHandler(t *testing.T) {
	h := FaviconHandler()

	req := httptest.NewRequest(http.MethodGet, "/favicon.svg", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	ct := rec.Header().Get("Content-Type")
	if ct != "image/svg+xml" {
		t.Errorf("Content-Type = %q; want %q", ct, "image/svg+xml")
	}

	body := rec.Body.String()
	if !strings.HasPrefix(body, "<svg") {
		t.Error("body is not an SVG document")
	}
}
