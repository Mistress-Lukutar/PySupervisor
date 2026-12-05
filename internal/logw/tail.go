// File:    tail.go
// Brief:   Tail-file helper for reading the most recent lines of a log file.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package logw

import (
	"fmt"
	"io"
	"os"
	"strings"
)

const tailWindowBytes = 256 * 1024 // read at most the last 256 KiB

// TailFile returns up to maxLines most recent lines of the file, oldest
// first, reading at most the last 256 KiB. truncated reports whether any
// earlier content exists beyond the returned window. maxLines must be >= 1.
func TailFile(path string, maxLines int) (lines []string, truncated bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, fmt.Errorf("read log %s: %w", path, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("read log %s: %w", path, err)
	}
	size := info.Size()
	if size == 0 {
		return nil, false, nil
	}

	windowStart := int64(0)
	if size > tailWindowBytes {
		windowStart = size - tailWindowBytes
	}

	if windowStart > 0 {
		if _, err := f.Seek(windowStart, io.SeekStart); err != nil {
			return nil, false, fmt.Errorf("read log %s: %w", path, err)
		}
	}

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, false, fmt.Errorf("read log %s: %w", path, err)
	}

	segments := strings.Split(string(data), "\n")
	// Drop trailing empty element caused by a final newline.
	if len(segments) > 0 && segments[len(segments)-1] == "" {
		segments = segments[:len(segments)-1]
	}

	// If we seeked into the file, the first segment is a partial line.
	if windowStart > 0 {
		truncated = true
		segments = segments[1:]
	}

	// Trim one trailing \r from each line (CRLF logs).
	for i := range segments {
		segments[i] = strings.TrimRight(segments[i], "\r")
	}

	lines = segments
	if len(lines) > maxLines {
		truncated = true
		lines = lines[len(lines)-maxLines:]
	}

	return lines, truncated, nil
}
