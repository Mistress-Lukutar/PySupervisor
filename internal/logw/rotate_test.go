// File:    rotate_test.go
// Brief:   Unit tests for the rotating log writer.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package logw

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readAll(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read %q: %v", path, err)
	}
	return string(data)
}

func TestRotatorBasicWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	w, err := New(path, 1<<20, 3)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got := readAll(t, path); got != "hello\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestRotatorRotatesAndKeeps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	// Small cap: each write is a bit less than the cap, so every second
	// write triggers a rotation.
	w, err := New(path, 10, 2)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer w.Close()
	for i := 0; i < 12; i++ {
		line := strings.Repeat("x", 8) + "\n"
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatalf("Write #%d: %v", i, err)
		}
	}
	got := readAll(t, path)
	if got == "" {
		t.Fatalf("active log must not be empty after writes")
	}
	// With cap 10 and 9-byte lines, the active file holds one line max.
	if lines := strings.Split(strings.TrimSpace(got), "\n"); len(lines) > 1 {
		t.Fatalf("active file should hold at most one line, got %q", got)
	}
	// Rotated files .1 and .2 must exist; .3 must not (keep = 2).
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("rotated .1 missing: %v", err)
	}
	if _, err := os.Stat(path + ".2"); err != nil {
		t.Fatalf("rotated .2 missing: %v", err)
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("rotated .3 must not exist with keep=2")
	}
}

func TestRotatorCreatesDirs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "deeper", "app.log")
	w, err := New(path, 1<<20, 1)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("ok\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
}
