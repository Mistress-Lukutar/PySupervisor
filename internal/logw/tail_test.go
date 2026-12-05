// File:    tail_test.go
// Brief:   Tests for the TailFile helper.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package logw

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailFile(t *testing.T) {
	type want struct {
		lines     []string
		truncated bool
	}
	tests := []struct {
		name    string
		content string
		max     int
		want    want
		isErr   error // nil means success; fs.ErrNotExist for missing file
	}{
		{
			name:    "empty file",
			content: "",
			max:     10,
			want:    want{lines: nil, truncated: false},
		},
		{
			name:    "fewer lines than maxLines",
			content: "l1\nl2\nl3\n",
			max:     10,
			want:    want{lines: []string{"l1", "l2", "l3"}, truncated: false},
		},
		{
			name:    "more lines than maxLines",
			content: "a\nb\nc\nd\ne\n",
			max:     2,
			want:    want{lines: []string{"d", "e"}, truncated: true},
		},
		{
			name:    "no trailing newline",
			content: "l1\nl2\npartial",
			max:     10,
			want:    want{lines: []string{"l1", "l2", "partial"}, truncated: false},
		},
		{
			name:    "CRLF lines",
			content: "l1\r\nl2\r\nl3\r\n",
			max:     10,
			want:    want{lines: []string{"l1", "l2", "l3"}, truncated: false},
		},
		{
			name:    "missing file",
			content: "",
			max:     10,
			isErr:   os.ErrNotExist,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "test.log")

			if tt.content != "" || tt.name != "missing file" {
				if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
					t.Fatalf("write test file: %v", err)
				}
			} else {
				// Remove the file so it does not exist.
				_ = os.Remove(path)
			}

			lines, truncated, err := TailFile(path, tt.max)

			if tt.isErr != nil {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !errors.Is(err, tt.isErr) {
					t.Fatalf("errors.Is(%v, %v) = false", err, tt.isErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(lines) != len(tt.want.lines) {
				t.Fatalf("lines count: got %d, want %d", len(lines), len(tt.want.lines))
			}
			for i := range lines {
				if lines[i] != tt.want.lines[i] {
					t.Errorf("line[%d]: got %q, want %q", i, lines[i], tt.want.lines[i])
				}
			}
			if truncated != tt.want.truncated {
				t.Errorf("truncated: got %v, want %v", truncated, tt.want.truncated)
			}
		})
	}
}

func TestTailFileLargeWindow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.log")

	// Build a ~300 KiB file: mostly padding so the window drops early content.
	var buf strings.Builder
	paddingLines := 27000
	for i := 0; i < paddingLines; i++ {
		fmt.Fprintf(&buf, "line%05d\n", i)
	}
	// Append 10 more lines at the very end.
	for i := paddingLines; i < paddingLines+10; i++ {
		fmt.Fprintf(&buf, "line%05d\n", i)
	}

	if err := os.WriteFile(path, []byte(buf.String()), 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	lines, truncated, err := TailFile(path, 100)
	if err != nil {
		t.Fatalf("TailFile: %v", err)
	}

	if !truncated {
		t.Error("expected truncated=true for >256 KiB file")
	}

	// The window (last 256 KiB) contains many lines; maxLines=100 clamps to 100.
	if len(lines) != 100 {
		t.Fatalf("expected 100 lines after clamp, got %d", len(lines))
	}

	// Verify the last returned line is the very last line we wrote.
	if lines[len(lines)-1] != fmt.Sprintf("line%05d", paddingLines+9) {
		t.Errorf("last line: got %q, want %q", lines[len(lines)-1],
			fmt.Sprintf("line%05d", paddingLines+9))
	}
}
