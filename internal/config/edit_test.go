// File:    edit_test.go
// Brief:   Unit tests for line-targeted TOML config editing.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.2

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetTaskEnabled_InsertReplaceNoOp(t *testing.T) {
	text := `[[task]]
name = "crasher"
path = "C:\\run.bat"
`
	// Insert when key absent.
	out, err := SetTaskEnabled(text, "crasher", false)
	if err != nil {
		t.Fatalf("SetTaskEnabled: %v", err)
	}
	if !strings.Contains(out, "enabled = false") {
		t.Fatalf("expected enabled=false inserted, got:\n%s", out)
	}

	// Exact output for LF insertion — no extra blank line after the inserted line.
	wantLF := `[[task]]
name = "crasher"
enabled = false
path = "C:\\run.bat"
`
	if out != wantLF {
		t.Fatalf("LF exact mismatch:\nwant:\n%s\ngot:\n%s", wantLF, out)
	}

	// Replace existing true→false.
	out2, err := SetTaskEnabled(out, "crasher", false)
	if err != nil {
		t.Fatalf("SetTaskEnabled replace: %v", err)
	}
	if out2 != out {
		t.Fatalf("expected no change when already false, diff:\n%s", out2)
	}

	// Flip to true then back.
	out3, err := SetTaskEnabled(out, "crasher", true)
	if err != nil {
		t.Fatalf("SetTaskEnabled flip: %v", err)
	}
	if !strings.Contains(out3, "enabled = true") {
		t.Fatalf("expected enabled=true, got:\n%s", out3)
	}

	out4, err := SetTaskEnabled(out3, "crasher", true)
	if err != nil {
		t.Fatalf("SetTaskEnabled no-op: %v", err)
	}
	if out4 != out3 {
		t.Fatalf("expected identical text on no-op")
	}

	// Unknown task.
	_, err = SetTaskEnabled(text, "ghost", false)
	if err == nil {
		t.Fatalf("expected error for unknown task")
	}
	if !strings.Contains(err.Error(), "not found in config") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestSetTaskEnabled_IdempotenceNoBlankLineAccumulation(t *testing.T) {
	text := `[[task]]
name = "t"
path = "x.bat"
enabled = true
`
	result, err := SetTaskEnabled(text, "t", false)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	if !strings.Contains(result, "enabled = false") {
		t.Fatalf("expected enabled=false, got:\n%s", result)
	}

	result2, err := SetTaskEnabled(result, "t", false)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if result2 != result {
		t.Fatalf("idempotence failed: second call changed text\nfirst:\n%s\nsecond:\n%s", result, result2)
	}

	result3, err := SetTaskEnabled(result2, "t", true)
	if err != nil {
		t.Fatalf("third call: %v", err)
	}
	result4, err := SetTaskEnabled(result3, "t", true)
	if err != nil {
		t.Fatalf("fourth call: %v", err)
	}
	if result4 != result3 {
		t.Fatalf("idempotence failed on true: second call changed text")
	}
}

func TestSetTaskEnabled_DecoyKeys(t *testing.T) {
	text := `[[task]]
name = "crasher"
nameplate = 'x'
path = "C:\\run.bat"
enabled_log = true
enabled = true
`
	out, err := SetTaskEnabled(text, "crasher", false)
	if err != nil {
		t.Fatalf("SetTaskEnabled: %v", err)
	}

	// enabled_log and nameplate must be byte-identical to input.
	if !strings.Contains(out, "nameplate = 'x'") {
		t.Fatalf("nameplate decoy lost:\n%s", out)
	}
	if !strings.Contains(out, "enabled_log = true") {
		t.Fatalf("enabled_log decoy lost:\n%s", out)
	}

	// Only the real enabled line should be false.
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		tr := strings.TrimSpace(line)
		if tr == "nameplate = 'x'" || tr == "enabled_log = true" {
			continue
		}
		if strings.HasPrefix(tr, "enabled = ") {
			eqIdx := strings.IndexByte(tr, '=')
			key := strings.TrimSpace(tr[:eqIdx])
			if key != "enabled" {
				continue
			}
			val := strings.TrimSpace(tr[eqIdx+1:])
			if idx := strings.Index(val, "#"); idx >= 0 {
				val = strings.TrimSpace(val[:idx])
			}
			if val != "false" {
				t.Fatalf("real enabled line not set to false: %q", line)
			}
		}
	}
}

func TestSetTaskEnabled_NoOpWithTrailingComment(t *testing.T) {
	text := `[[task]]
name = "crasher"
path = "C:\\run.bat"
enabled = true # keep autoscaling
`
	out, err := SetTaskEnabled(text, "crasher", true)
	if err != nil {
		t.Fatalf("SetTaskEnabled no-op with comment: %v", err)
	}
	if out != text {
		t.Fatalf("expected no change when already true with trailing comment:\nwant:\n%s\ngot:\n%s", text, out)
	}
	// Comment must survive.
	if !strings.Contains(out, "# keep autoscaling") {
		t.Fatalf("trailing comment lost:\n%s", out)
	}
}

func TestSetTaskEnabled_CRLF(t *testing.T) {
	text := "[[task]]\r\nname = \"crasher\"\r\npath = \"C:\\\\run.bat\"\r\n"
	out, err := SetTaskEnabled(text, "crasher", false)
	if err != nil {
		t.Fatalf("SetTaskEnabled CRLF: %v", err)
	}

	// Exact expected output for CRLF insertion.
	want := "[[task]]\r\nname = \"crasher\"\r\nenabled = false\r\npath = \"C:\\\\run.bat\"\r\n"
	if out != want {
		t.Fatalf("CRLF exact mismatch:\nwant:\n%q\ngot:\n%q", want, out)
	}

	// The inserted line must use \r\n.
	if !strings.Contains(out, "enabled = false\r\n") {
		t.Fatalf("expected enabled=false with CRLF, got:\n%q", out)
	}
	// No lone \n inside that line (i.e., the line ending should be \r\n not just \n).
	lines := strings.Split(out, "\r\n")
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "enabled") && strings.Contains(line, "\n") {
			t.Fatalf("lone \\n found in enabled line: %q", line)
		}
	}
}

func TestSetTaskEnabled_MultipleBlocks(t *testing.T) {
	text := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\run.bat"

[[task]]
name = "healthy"
path = "C:\\app.py"
`
	out, err := SetTaskEnabled(text, "crasher", false)
	if err != nil {
		t.Fatalf("SetTaskEnabled: %v", err)
	}

	// The healthy block should be byte-identical (preserved).
	wantHealthy := `[[task]]
name = "healthy"
path = "C:\\app.py"
`
	if !strings.Contains(out, wantHealthy) {
		t.Fatalf("healthy block not preserved:\n%s", out)
	}
	if !strings.Contains(out, `crasher"`) && strings.Contains(out, "enabled") {
		// Verify enabled is near crasher.
		idx := strings.Index(out, "crasher")
		part := out[idx:]
		if !strings.Contains(part, "enabled = false") {
			t.Fatalf("enabled=false not in crasher block:\n%s", part)
		}
	}
}

func TestSetTaskEnabled_SecondBlockRegression(t *testing.T) {
	// Regression: findTaskBlock used to skip the next [[task]] header when
	// scanning past a non-matching block, so any task after the first one
	// was reported as "not found in config".
	text := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\run.bat"

[[task]]
name = "healthy"
path = "C:\\app.py"
`
	out, err := SetTaskEnabled(text, "healthy", false)
	if err != nil {
		t.Fatalf("SetTaskEnabled second block: %v", err)
	}
	idx := strings.Index(out, "healthy")
	if idx < 0 {
		t.Fatalf("healthy task lost:\n%s", out)
	}
	if !strings.Contains(out[idx:], "enabled = false") {
		t.Fatalf("enabled=false not inserted in healthy block:\n%s", out)
	}
	// The first block must remain untouched.
	if strings.Contains(out[:idx], "enabled") {
		t.Fatalf("crasher block modified:\n%s", out[:idx])
	}
}

func TestSetTaskEnabled_LiteralNameAndComments(t *testing.T) {
	text := `[[task]]
name = 'crasher'
# This is a comment that must survive
path = "C:\\run.bat"
`
	out, err := SetTaskEnabled(text, "crasher", false)
	if err != nil {
		t.Fatalf("SetTaskEnabled literal name: %v", err)
	}
	if !strings.Contains(out, "# This is a comment that must survive") {
		t.Fatalf("comment not preserved:\n%s", out)
	}
	if !strings.Contains(out, "enabled = false") {
		t.Fatalf("enabled=false not found:\n%s", out)
	}
}

// TestInsertTask_StartDelay verifies that a non-zero start delay is rendered
// into the block, zero is omitted, and the value survives a Load round-trip.
func TestInsertTask_StartDelay(t *testing.T) {
	base := `[supervisor]

[[task]]
name = "crasher"
path = "C:\\run.bat"
`
	task := &Task{
		Name:          "delayed",
		Path:          "C:\\app.py",
		Enabled:       true,
		StartDelay:    5 * time.Minute,
		RestartDelay:  5 * time.Second,
		BackoffMult:   1.0,
		BackoffMax:    60 * time.Second,
		MaxRestarts:   5,
		RestartWindow: 5 * time.Minute,
		StableAfter:   time.Minute,
		Cooldown:      10 * time.Minute,
	}

	// hasStartDelayKey reports whether a rendered key line starts with
	// start_delay_sec (a plain Contains would also match restart_delay_sec).
	hasStartDelayKey := func(text string) bool {
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "start_delay_sec") {
				return true
			}
		}
		return false
	}

	out, err := InsertTask(base, task)
	if err != nil {
		t.Fatalf("InsertTask: %v", err)
	}
	if !hasStartDelayKey(out) {
		t.Fatalf("start_delay_sec not rendered:\n%s", out)
	}

	// Round-trip through Load.
	tmpPath := filepath.Join(t.TempDir(), "supervisor.toml")
	if err := os.WriteFile(tmpPath, []byte(out), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("Load round-trip: %v", err)
	}
	got := cfg.Task("delayed")
	if got == nil {
		t.Fatalf("delayed task not found in loaded config")
	}
	if got.StartDelay != 5*time.Minute {
		t.Fatalf("start delay = %v, want %v", got.StartDelay, 5*time.Minute)
	}

	// Zero delay must not render the key (keeps default blocks clean).
	task.StartDelay = 0
	out2, err := InsertTask(base, task)
	if err != nil {
		t.Fatalf("InsertTask zero delay: %v", err)
	}
	if hasStartDelayKey(out2) {
		t.Fatalf("start_delay_sec rendered for zero delay:\n%s", out2)
	}
}

func TestInsertTask_AppendAndDuplicate(t *testing.T) {
	text := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\run.bat"
`
	task := &Task{
		Name:          "newtask",
		Path:          "C:\\app.py",
		Args:          []string{"--flag"},
		Cwd:           "",
		Interpreter:   "",
		Enabled:       true,
		RestartDelay:  5 * time.Second,
		BackoffMult:   1.0,
		BackoffMax:    60 * time.Second,
		MaxRestarts:   5,
		RestartWindow: 5 * time.Minute,
		StableAfter:   time.Minute,
		Cooldown:      10 * time.Minute,
	}

	out, err := InsertTask(text, task)
	if err != nil {
		t.Fatalf("InsertTask: %v", err)
	}
	if !strings.Contains(out, `name = "newtask"`) {
		t.Fatalf("new task not found in output:\n%s", out)
	}
	if !strings.Contains(out, `path = "C:\\app.py"`) {
		t.Fatalf("new task path not found")
	}

	// Verify blank line separator: the new block should be preceded by \n\n.
	if !strings.Contains(out, "\n\n[[task]]\nname = \"newtask\"") {
		t.Fatalf("expected blank line separator before new block:\n%s", out)
	}

	// Duplicate name → error.
	_, err = InsertTask(out, task)
	if err == nil {
		t.Fatalf("expected error for duplicate task name")
	}
	if !strings.Contains(err.Error(), "already exists in config") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestInsertTask_CRLF(t *testing.T) {
	text := "[supervisor]\r\napi_addr = \"127.0.0.1:8493\"\r\n\r\n[[task]]\r\nname = \"crasher\"\r\npath = \"C:\\\\run.bat\"\r\n"
	task := &Task{
		Name:          "newtask",
		Path:          "C:\\app.py",
		Args:          []string{"--flag"},
		Cwd:           "",
		Interpreter:   "",
		Enabled:       true,
		RestartDelay:  5 * time.Second,
		BackoffMult:   1.0,
		BackoffMax:    60 * time.Second,
		MaxRestarts:   5,
		RestartWindow: 5 * time.Minute,
		StableAfter:   time.Minute,
		Cooldown:      10 * time.Minute,
	}

	out, err := InsertTask(text, task)
	if err != nil {
		t.Fatalf("InsertTask CRLF: %v", err)
	}

	// Verify CRLF throughout — no bare \n inside a line.
	lines := strings.Split(out, "\r\n")
	for _, line := range lines {
		if strings.Contains(line, "\n") && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			t.Fatalf("bare \\n found in line: %q", line)
		}
	}

	// Verify exactly one blank-line separator before new block.
	if !strings.Contains(out, "\r\n\r\n[[task]]\r\nname = \"newtask\"") {
		t.Fatalf("expected CRLF blank-line separator before new block:\n%s", out)
	}

	// Round-trip through Load with the new task's values intact.
	tmpDir := t.TempDir()
	tmpPath := filepath.Join(tmpDir, "supervisor.toml")
	if err := os.WriteFile(tmpPath, []byte(out), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}

	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("Load round-trip CRLF: %v", err)
	}
	if len(cfg.Tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(cfg.Tasks))
	}
	newTask := cfg.Task("newtask")
	if newTask == nil {
		t.Fatalf("newtask not found in loaded config")
	}
	if newTask.Name != task.Name {
		t.Fatalf("name = %q, want %q", newTask.Name, task.Name)
	}
	if newTask.Path != task.Path {
		t.Fatalf("path = %q, want %q", newTask.Path, task.Path)
	}
}

func TestReplaceTask_UpdateAndRemoveKeys(t *testing.T) {
	text := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\old.bat"
args = ["a", "b"]
cwd = "C:\\work"
interpreter = "python3"
enabled = true
restart_delay_sec = 5
`
	task := &Task{
		Name:          "crasher",
		Path:          "C:\\new.py",
		Args:          []string{"--x"},
		Cwd:           "",
		Interpreter:   "",
		Enabled:       false,
		RestartDelay:  10 * time.Second,
		BackoffMult:   1.0,
		BackoffMax:    60 * time.Second,
		MaxRestarts:   3,
		RestartWindow: 5 * time.Minute,
		StableAfter:   time.Minute,
		Cooldown:      10 * time.Minute,
	}

	out, err := ReplaceTask(text, task)
	if err != nil {
		t.Fatalf("ReplaceTask: %v", err)
	}
	if strings.Contains(out, "interpreter") {
		t.Fatalf("interpreter should be removed, got:\n%s", out)
	}
	if !strings.Contains(out, `path = "C:\\new.py"`) {
		t.Fatalf("path not updated")
	}
	if !strings.Contains(out, "enabled = false") {
		t.Fatalf("enabled should be false")
	}

	// Missing task → error.
	task2 := &Task{Name: "ghost", Path: "x.bat"}
	_, err = ReplaceTask(text, task2)
	if err == nil {
		t.Fatalf("expected error for missing task")
	}
	if !strings.Contains(err.Error(), "not found in config") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestReplaceTask_QuotedPathRoundTrip(t *testing.T) {
	text := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\run.bat"
`
	task := &Task{
		Name:          "crasher",
		Path:          `C:\a "b"\x.py`,
		Args:          []string{"--flag"},
		Cwd:           "",
		Interpreter:   "",
		Enabled:       true,
		RestartDelay:  time.Second,
		BackoffMult:   1.0,
		BackoffMax:    30 * time.Second,
		MaxRestarts:   5,
		RestartWindow: 5 * time.Minute,
		StableAfter:   time.Minute,
		Cooldown:      10 * time.Minute,
	}

	out, err := ReplaceTask(text, task)
	if err != nil {
		t.Fatalf("ReplaceTask quoted path: %v", err)
	}

	// Parse back through Load — path must round-trip correctly.
	tmpDir := t.TempDir()
	tmpPath := filepath.Join(tmpDir, "supervisor.toml")
	if err := os.WriteFile(tmpPath, []byte(out), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}

	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("Load round-trip quoted path: %v", err)
	}
	if len(cfg.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(cfg.Tasks))
	}
	got := cfg.Tasks[0]
	if got.Path != task.Path {
		t.Fatalf("path = %q, want %q", got.Path, task.Path)
	}
}

func TestRemoveTaskBlock_RemoveAndMissing(t *testing.T) {
	text := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\run.bat"

[[task]]
name = "healthy"
path = "C:\\app.py"
`
	out, err := RemoveTaskBlock(text, "crasher")
	if err != nil {
		t.Fatalf("RemoveTaskBlock: %v", err)
	}
	if strings.Contains(out, "crasher") {
		t.Fatalf("crasher block not removed:\n%s", out)
	}
	if !strings.Contains(out, "healthy") {
		t.Fatalf("healthy block should remain")
	}

	// Missing → error.
	_, err = RemoveTaskBlock(text, "ghost")
	if err == nil {
		t.Fatalf("expected error for missing task")
	}
	if !strings.Contains(err.Error(), "not found in config") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestRoundTrip(t *testing.T) {
	task := &Task{
		Name:          "rtask",
		Path:          `C:\path\with\"quotes.bat`,
		Args:          []string{},
		Cwd:           "",
		Interpreter:   "",
		Enabled:       true,
		RestartDelay:  time.Second,
		BackoffMult:   1.5,
		BackoffMax:    30 * time.Second,
		MaxRestarts:   2,
		RestartWindow: 30 * time.Second,
		StableAfter:   30 * time.Second,
		Cooldown:      10 * time.Minute,
	}

	text := `[supervisor]
api_addr = "127.0.0.1:8493"
`
	out, err := InsertTask(text, task)
	if err != nil {
		t.Fatalf("InsertTask: %v", err)
	}

	tmpDir := t.TempDir()
	tmpPath := filepath.Join(tmpDir, "supervisor.toml")
	if err := os.WriteFile(tmpPath, []byte(out), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}

	cfg, err := Load(tmpPath)
	if err != nil {
		t.Fatalf("Load round-trip: %v", err)
	}
	if len(cfg.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(cfg.Tasks))
	}
	got := cfg.Tasks[0]

	if got.Name != task.Name {
		t.Fatalf("name = %q, want %q", got.Name, task.Name)
	}
	if got.Path != task.Path {
		t.Fatalf("path = %q, want %q", got.Path, task.Path)
	}
	if len(got.Args) != 0 {
		t.Fatalf("args should be empty, got %v", got.Args)
	}
	if got.BackoffMult != task.BackoffMult {
		t.Fatalf("backoff_mult = %v, want %v", got.BackoffMult, task.BackoffMult)
	}
	if got.RestartDelay != task.RestartDelay {
		t.Fatalf("restart_delay = %v, want %v", got.RestartDelay, task.RestartDelay)
	}
	if got.BackoffMax != task.BackoffMax {
		t.Fatalf("backoff_max = %v, want %v", got.BackoffMax, task.BackoffMax)
	}
	if got.MaxRestarts != task.MaxRestarts {
		t.Fatalf("max_restarts = %d, want %d", got.MaxRestarts, task.MaxRestarts)
	}
	if got.RestartWindow != task.RestartWindow {
		t.Fatalf("restart_window = %v, want %v", got.RestartWindow, task.RestartWindow)
	}
	if got.StableAfter != task.StableAfter {
		t.Fatalf("stable_after = %v, want %v", got.StableAfter, task.StableAfter)
	}
	if got.Cooldown != task.Cooldown {
		t.Fatalf("cooldown = %v, want %v", got.Cooldown, task.Cooldown)
	}
	if got.Enabled != task.Enabled {
		t.Fatalf("enabled = %v, want %v", got.Enabled, task.Enabled)
	}
}

func TestApplyEdit(t *testing.T) {
	base := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\run.bat"
`
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "supervisor.toml")
	if err := os.WriteFile(path, []byte(base), 0o644); err != nil {
		t.Fatalf("write base: %v", err)
	}

	// Happy path.
	err := ApplyEdit(path, func(text string) (string, error) {
		return SetTaskEnabled(text, "crasher", false)
	})
	if err != nil {
		t.Fatalf("ApplyEdit happy: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "enabled = false") {
		t.Fatalf("edit not applied:\n%s", string(data))
	}
	// No tmp left.
	entries, _ := os.ReadDir(tmpDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".gui-edit.tmp") {
			t.Fatalf("tmp file still exists: %s", e.Name())
		}
	}

	// No-op edit.
	beforeData, _ := os.ReadFile(path)
	err = ApplyEdit(path, func(text string) (string, error) {
		return text, nil // same text
	})
	if err != nil {
		t.Fatalf("ApplyEdit no-op: %v", err)
	}
	afterData, _ := os.ReadFile(path)
	if !bytesEqual(beforeData, afterData) {
		t.Fatalf("no-op changed file content")
	}

	// Failing validation (duplicate task name).
	dupText := `[supervisor]
api_addr = "127.0.0.1:8493"

[[task]]
name = "crasher"
path = "C:\\run.bat"

[[task]]
name = "crasher"
path = "C:\\other.bat"
`
	err = ApplyEdit(path, func(text string) (string, error) {
		return dupText, nil
	})
	if err == nil {
		t.Fatalf("expected validation error for duplicate task")
	}
	if !strings.Contains(err.Error(), "failed validation") {
		t.Fatalf("wrong error: %v", err)
	}

	// Original bytes intact.
	finalData, _ := os.ReadFile(path)
	if !bytesEqual(beforeData, finalData) {
		t.Fatalf("original content not preserved after failed validation")
	}

	// No tmp left.
	entries, _ = os.ReadDir(tmpDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".gui-edit.tmp") {
			t.Fatalf("tmp file still exists after fail: %s", e.Name())
		}
	}
}

// bytesEqual compares two byte slices.
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
