// File:    rotate.go
// Brief:   Size-capped rotating file writer for supervisor and task logs.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package logw

import (
	"fmt"
	"os"
	"sync"
)

// Rotator is a concurrency-safe io.WriteCloser that rotates the underlying
// file once its size exceeds a cap. Rotated files are named path.1, path.2,
// ... up to keep, with older files shifted away.
type Rotator struct {
	mu   sync.Mutex
	path string
	max  int64
	keep int
	f    *os.File
	size int64
}

// New creates the parent directory if needed and opens the log file for
// appending. maxBytes must be positive; keep must be at least 1.
func New(path string, maxBytes int64, keep int) (*Rotator, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("logw: maxBytes must be > 0 (path %q)", path)
	}
	if keep < 1 {
		return nil, fmt.Errorf("logw: keep must be >= 1 (path %q)", path)
	}
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		return nil, fmt.Errorf("logw: create log dir for %q: %w", path, err)
	}
	r := &Rotator{path: path, max: maxBytes, keep: keep}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

// Write appends p to the log, rotating first if the size cap would be
// exceeded. A failed write is reported to the caller but never panics.
func (w *Rotator) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, fmt.Errorf("logw: writer closed (path %q)", w.path)
	}
	if w.size > 0 && w.size+int64(len(p)) > w.max {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// Close flushes and closes the underlying file. Close is idempotent.
func (w *Rotator) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// rotateLocked shifts rotated files away and reopens a fresh file.
// Caller must hold w.mu.
func (w *Rotator) rotateLocked() error {
	if err := w.f.Close(); err != nil {
		return fmt.Errorf("logw: close before rotate %q: %w", w.path, err)
	}
	w.f = nil
	// Shift path.keep-1 ... path.1, then the active file becomes path.1.
	for i := w.keep - 1; i >= 1; i-- {
		old := rotatedName(w.path, i)
		next := rotatedName(w.path, i+1)
		if _, err := os.Stat(old); err == nil {
			_ = os.Remove(next)
			if err := os.Rename(old, next); err != nil {
				return fmt.Errorf("logw: rotate %q -> %q: %w", old, next, err)
			}
		}
	}
	if err := os.Rename(w.path, rotatedName(w.path, 1)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("logw: rotate %q: %w", w.path, err)
	}
	if err := w.open(); err != nil {
		return err
	}
	return nil
}

// open opens the active file for appending and records its size.
// Caller must hold w.mu.
func (w *Rotator) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("logw: open %q: %w", w.path, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return fmt.Errorf("logw: stat %q: %w", w.path, err)
	}
	w.f = f
	w.size = info.Size()
	return nil
}

func rotatedName(path string, i int) string {
	return fmt.Sprintf("%s.%d", path, i)
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '\\' || path[i] == '/' {
			return path[:i]
		}
	}
	return "."
}
