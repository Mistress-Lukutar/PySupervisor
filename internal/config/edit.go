// File:    edit.go
// Brief:   Line-targeted TOML config editor for task blocks.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.3

package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// eolFromText inspects the first line of text and returns "\r\n" or "\n".
func eolFromText(text string) string {
	idx := strings.IndexByte(text, '\n')
	if idx < 0 {
		return "\n"
	}
	if idx > 0 && text[idx-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// isSectionHeader reports whether a line starts a TOML section (top-level [x] or [[y]]).
func isSectionHeader(line string) bool {
	s := strings.TrimSpace(line)
	if len(s) == 0 || s[0] != '[' {
		return false
	}
	return true
}

// findTaskBlock returns the line indices [start, end) of the [[task]] block whose
// name key matches name. start is the header line; end is exclusive (first line after
// the block or len(lines)). Returns error if no matching block is found.
func findTaskBlock(lines []string, name string) (int, int, error) {
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "[[task]]") {
			continue
		}
		blockStart := i
		// Scan forward to find the name key line.
		nameIdx := -1
		j := i + 1
		for j < len(lines) {
			tr := strings.TrimSpace(lines[j])
			if tr == "" {
				j++
				continue
			}
			if isSectionHeader(tr) && !strings.HasPrefix(tr, "[[") {
				break
			}
			if strings.HasPrefix(strings.TrimSpace(lines[j]), "[[task]]") {
				break
			}
			if stringsMatchNameKey(lines[j]) && nameIdx < 0 {
				val := extractNameValue(lines[j])
				if val == name {
					nameIdx = j
				}
			}
			j++
		}
		if nameIdx >= 0 {
			// Block extends from blockStart to j (exclusive).
			return blockStart, j, nil
		}
		// Skip past this block without skipping the next [[task]] header
		// (the outer loop's i++ must land ON line j, not past it).
		i = j - 1
	}
	return 0, 0, fmt.Errorf("task %q: not found in config", name)
}

// stringsMatchNameKey checks if a line is a name = <value> assignment.
func stringsMatchNameKey(line string) bool {
	s := strings.TrimSpace(line)
	eqIdx := strings.IndexByte(s, '=')
	if eqIdx < 0 {
		return false
	}
	key := strings.TrimSpace(s[:eqIdx])
	return key == "name"
}

// extractNameValue extracts the TOML string value from a name = "..." line.
func extractNameValue(line string) string {
	s := strings.TrimSpace(line)
	// Find the = sign.
	eqIdx := strings.IndexByte(s, '=')
	if eqIdx < 0 {
		return ""
	}
	val := strings.TrimSpace(s[eqIdx+1:])
	if len(val) == 0 {
		return ""
	}
	if val[0] == '"' {
		// Basic string: parse until unescaped quote.
		return parseBasicString(val[1:])
	}
	if val[0] == '\'' {
		// Literal string: read until closing single quote.
		end := strings.IndexByte(val[1:], '\'')
		if end < 0 {
			return ""
		}
		return val[1 : 1+end]
	}
	return ""
}

// parseBasicString parses a TOML basic string (without the opening quote),
// handling escape sequences.
func parseBasicString(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			if i+1 >= len(s) {
				out.WriteByte('\\')
				continue
			}
			switch s[i+1] {
			case '"':
				out.WriteByte('"')
				i++
			case '\\':
				out.WriteByte('\\')
				i++
			case 'n':
				out.WriteByte('\n')
				i++
			case 'r':
				out.WriteByte('\r')
				i++
			case 't':
				out.WriteByte('\t')
				i++
			default:
				out.WriteByte(s[i])
			}
		} else if s[i] == '"' {
			break
		} else {
			out.WriteByte(s[i])
		}
	}
	return out.String()
}

// escapeTOMLString escapes a Go string for use in a TOML basic string.
func escapeTOMLString(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			out.WriteString(`\\`)
		case '"':
			out.WriteString(`\"`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 {
				out.WriteString(fmt.Sprintf("\\u%04x", r))
			} else {
				out.WriteRune(r)
			}
		}
	}
	return out.String()
}

// formatSeconds formats a float64 as an integer if integral, otherwise shortest repr.
func formatSeconds(v float64) string {
	if v == float64(int64(v)) && v >= -1e15 && v <= 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// enabledValue returns the TOML text for a boolean.
func enabledValue(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// SetTaskEnabled locates the [[task]] block whose name key matches name and sets or
// inserts the enabled field. If the effective value already equals requested, returns
// text unchanged.
func SetTaskEnabled(text, name string, enabled bool) (string, error) {
	lines := strings.Split(text, "\n")
	start, end, err := findTaskBlock(lines, name)
	if err != nil {
		return "", err
	}

	eol := eolFromText(text)

	// Check if the effective value already matches.
	for i := start + 1; i < end; i++ {
		tr := strings.TrimSpace(lines[i])
		if strings.Contains(tr, "=") {
			eqIdx := strings.IndexByte(tr, '=')
			key := strings.TrimSpace(tr[:eqIdx])
			if key != "enabled" {
				continue
			}
			valStr := strings.TrimSpace(strings.SplitN(tr, "=", 2)[1])
			// Strip trailing comment for no-op detection.
			if idx := strings.Index(valStr, "#"); idx >= 0 {
				valStr = strings.TrimSpace(valStr[:idx])
			}
			if (valStr == "true" && enabled) || (valStr == "false" && !enabled) {
				return text, nil
			}
			// Replace the line.
			var elem string
			if eol == "\r\n" {
				elem = "enabled = " + enabledValue(enabled) + "\r"
			} else {
				elem = "enabled = " + enabledValue(enabled)
			}
			lines[i] = elem
			return strings.Join(lines, "\n"), nil
		}
	}

	// Insert after the name key line.
	nameIdx := -1
	for i := start + 1; i < end; i++ {
		if stringsMatchNameKey(lines[i]) {
			nameIdx = i
			break
		}
	}
	if nameIdx < 0 {
		return "", fmt.Errorf("task %q: not found in config", name)
	}

	var insertLine string
	if eol == "\r\n" {
		insertLine = "enabled = " + enabledValue(enabled) + "\r"
	} else {
		insertLine = "enabled = " + enabledValue(enabled)
	}
	newLines := make([]string, 0, len(lines)+1)
	newLines = append(newLines, lines[:nameIdx+1]...)
	newLines = append(newLines, insertLine)
	newLines = append(newLines, lines[nameIdx+1:]...)
	return strings.Join(newLines, "\n"), nil
}

// InsertTask appends a new [[task]] block at the end of the config text.
func InsertTask(text string, t *Task) (string, error) {
	// Check for duplicate name.
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "[[task]]") {
			continue
		}
		j := i + 1
		for j < len(lines) {
			tr := strings.TrimSpace(lines[j])
			if tr == "" {
				j++
				continue
			}
			if isSectionHeader(tr) && !strings.HasPrefix(tr, "[[") {
				break
			}
			if strings.HasPrefix(strings.TrimSpace(lines[j]), "[[task]]") {
				break
			}
			if stringsMatchNameKey(lines[j]) {
				val := extractNameValue(lines[j])
				if val == t.Name {
					return "", fmt.Errorf("task %q: already exists in config", t.Name)
				}
			}
			j++
		}
		i = j - 1 // outer loop i++ will advance to j
	}

	eol := eolFromText(text)
	block := renderBlock(t, eol)

	var result strings.Builder
	result.WriteString(text)
	if !strings.HasSuffix(text, "\n") {
		result.WriteString(eol)
	}
	result.WriteString(eol) // one blank line separator
	result.WriteString(block)
	return result.String(), nil
}

// ReplaceTask replaces the entire [[task]] block whose name matches t.Name with a
// rendered block for t.
func ReplaceTask(text string, t *Task) (string, error) {
	lines := strings.Split(text, "\n")
	start, end, err := findTaskBlock(lines, t.Name)
	if err != nil {
		return "", err
	}

	eol := eolFromText(text)
	block := renderBlock(t, eol)
	blockLines := strings.Split(block, "\n")

	newLines := make([]string, 0, len(lines)-end+start+len(blockLines))
	newLines = append(newLines, lines[:start]...)
	newLines = append(newLines, blockLines...)
	newLines = append(newLines, lines[end:]...)
	return strings.Join(newLines, "\n"), nil
}

// RemoveTaskBlock removes the [[task]] block whose name key matches name.
func RemoveTaskBlock(text, name string) (string, error) {
	lines := strings.Split(text, "\n")
	start, end, err := findTaskBlock(lines, name)
	if err != nil {
		return "", err
	}

	newLines := make([]string, 0, len(lines)-(end-start))
	newLines = append(newLines, lines[:start]...)
	newLines = append(newLines, lines[end:]...)
	return strings.Join(newLines, "\n"), nil
}

// renderBlock produces a TOML [[task]] block as a string using the given eol.
func renderBlock(t *Task, eol string) string {
	var b strings.Builder
	b.WriteString("[[task]]" + eol)
	b.WriteString(fmt.Sprintf("name = \"%s\"%s", escapeTOMLString(t.Name), eol))
	b.WriteString(fmt.Sprintf("path = \"%s\"%s", escapeTOMLString(t.Path), eol))

	if len(t.Args) > 0 {
		argsStr := ""
		for i, a := range t.Args {
			if i > 0 {
				argsStr += ", "
			}
			argsStr += fmt.Sprintf("\"%s\"", escapeTOMLString(a))
		}
		b.WriteString(fmt.Sprintf("args = [%s]%s", argsStr, eol))
	}

	if t.Cwd != "" {
		b.WriteString(fmt.Sprintf("cwd = \"%s\"%s", escapeTOMLString(t.Cwd), eol))
	}

	if t.Interpreter != "" {
		b.WriteString(fmt.Sprintf("interpreter = \"%s\"%s", escapeTOMLString(t.Interpreter), eol))
	}

	b.WriteString(fmt.Sprintf("enabled = %s%s", enabledValue(t.Enabled), eol))

	// Omitted at the default: the key only appears when a delay is set.
	if t.StartDelay > 0 {
		b.WriteString(fmt.Sprintf("start_delay_sec = %s%s", formatSeconds(t.StartDelay.Seconds()), eol))
	}

	b.WriteString(fmt.Sprintf("restart_delay_sec = %s%s", formatSeconds(t.RestartDelay.Seconds()), eol))

	if t.BackoffMult != 1.0 {
		b.WriteString(fmt.Sprintf("restart_backoff_mult = %s%s", strconv.FormatFloat(t.BackoffMult, 'g', -1, 64), eol))
	}

	b.WriteString(fmt.Sprintf("restart_max_delay_sec = %s%s", formatSeconds(t.BackoffMax.Seconds()), eol))

	b.WriteString(fmt.Sprintf("max_restarts = %s%s", strconv.Itoa(t.MaxRestarts), eol))

	b.WriteString(fmt.Sprintf("restart_window_sec = %s%s", formatSeconds(t.RestartWindow.Seconds()), eol))

	b.WriteString(fmt.Sprintf("stable_after_sec = %s%s", formatSeconds(t.StableAfter.Seconds()), eol))

	b.WriteString(fmt.Sprintf("cooldown_sec = %s%s", formatSeconds(t.Cooldown.Seconds()), eol))

	return b.String()
}

// ApplyEdit reads the file at path, applies edit(text), validates the result via Load
// on a temp file, and atomically replaces the original on success. If newText equals
// the original text, no write is performed.
func ApplyEdit(path string, edit func(string) (string, error)) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}

	newText, err := edit(string(data))
	if err != nil {
		return err
	}

	if newText == string(data) {
		return nil
	}

	tmpPath := path + ".gui-edit.tmp"
	if err := os.WriteFile(tmpPath, []byte(newText), 0o644); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}

	if _, err := Load(tmpPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("edited config failed validation: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("rename temp to path: %w", err)
	}

	return nil
}
