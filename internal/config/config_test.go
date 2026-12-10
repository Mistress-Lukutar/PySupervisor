// File:    config_test.go
// Brief:   Unit tests for TOML configuration loading and validation.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.1

package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "supervisor.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return path
}

func TestLoadMinimal(t *testing.T) {
	path := writeTemp(t, `
[[task]]
name = "app"
path = "C:\\x\\run.bat"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(cfg.Tasks))
	}
	task := cfg.Tasks[0]
	if task.Name != "app" || !task.Enabled {
		t.Fatalf("unexpected task %+v", task)
	}
	if task.RestartDelay != DefaultRestartDelay {
		t.Fatalf("default restart delay = %v, want %v", task.RestartDelay, DefaultRestartDelay)
	}
	if task.MaxRestarts != 5 {
		t.Fatalf("default max_restarts = %d, want 5", task.MaxRestarts)
	}
	if cfg.Settings.APIAddr != DefaultAPIAddr {
		t.Fatalf("default api_addr = %q", cfg.Settings.APIAddr)
	}
	if !filepath.IsAbs(cfg.Settings.LogDir) {
		t.Fatalf("log_dir must resolve to absolute path, got %q", cfg.Settings.LogDir)
	}
}

func TestLoadFull(t *testing.T) {
	path := writeTemp(t, `
[supervisor]
api_addr = "127.0.0.1:9000"
api_token = "secret"
log_file_max_mb = 2
log_file_keep = 7

[[task]]
name = "bot"
path = 'C:\_Source\_Python\tg_bot\start.bat'
args = ["--flag", "1"]
cwd = 'C:\_Source\_Python\tg_bot'
enabled = false
restart_delay_sec = 2.5
restart_backoff_mult = 2
max_restarts = 0
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Settings.APIAddr != "127.0.0.1:9000" || cfg.Settings.APIToken != "secret" {
		t.Fatalf("settings not applied: %+v", cfg.Settings)
	}
	if cfg.Settings.LogFileMax != 2<<20 || cfg.Settings.LogFileKeep != 7 {
		t.Fatalf("log settings not applied: %+v", cfg.Settings)
	}
	task := cfg.Task("bot")
	if task == nil {
		t.Fatalf("task bot missing")
	}
	if task.Enabled {
		t.Fatalf("enabled should be false")
	}
	if task.RestartDelay != 2500*time.Millisecond {
		t.Fatalf("restart delay = %v", task.RestartDelay)
	}
	if task.BackoffMult != 2 || task.MaxRestarts != 0 {
		t.Fatalf("backoff settings wrong: %+v", task)
	}
	if task.Args[1] != "1" {
		t.Fatalf("args not preserved: %v", task.Args)
	}
}

func TestLoadRelativeLogDir(t *testing.T) {
	path := writeTemp(t, `
[supervisor]
log_dir = "mylogs"

[[task]]
name = "app"
path = "x.bat"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := filepath.Join(filepath.Dir(path), "mylogs")
	if cfg.Settings.LogDir != want {
		t.Fatalf("log_dir = %q, want %q", cfg.Settings.LogDir, want)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]string{
		"missing name": `
[[task]]
path = "x.bat"
`,
		"empty path": `
[[task]]
name = "app"
`,
		"bad name": `
[[task]]
name = "bad name!"
path = "x.bat"
`,
		"duplicate name": `
[[task]]
name = "app"
path = "x.bat"

[[task]]
name = "app"
path = "y.bat"
`,
		"negative delay": `
[[task]]
name = "app"
path = "x.bat"
restart_delay_sec = -1
`,
		"negative start delay": `
[[task]]
name = "app"
path = "x.bat"
start_delay_sec = -1
`,
		"backoff below 1": `
[[task]]
name = "app"
path = "x.bat"
restart_backoff_mult = 0.5
`,
		"keep below 1": `
[supervisor]
log_file_keep = 0
`,
	}
	for label, content := range cases {
		t.Run(label, func(t *testing.T) {
			path := writeTemp(t, content)
			if _, err := Load(path); err == nil {
				t.Fatalf("expected error for %s", label)
			}
		})
	}
}

func TestTaskEqual(t *testing.T) {
	a := &Task{Name: "x", Path: "p", Args: []string{"1"}}
	same := &Task{Name: "x", Path: "p", Args: []string{"1"}}
	changed := &Task{Name: "x", Path: "p", Args: []string{"2"}}
	if !a.Equal(same) {
		t.Fatalf("equal tasks reported as different")
	}
	if a.Equal(changed) {
		t.Fatalf("changed task reported as equal")
	}
	delayChanged := &Task{Name: "x", Path: "p", Args: []string{"1"}, StartDelay: time.Second}
	if a.Equal(delayChanged) {
		t.Fatalf("task with a different start delay reported as equal")
	}
}

// TestLoadStartDelay verifies start_delay_sec: omitted means zero (immediate
// start), a value is converted to a duration.
func TestLoadStartDelay(t *testing.T) {
	path := writeTemp(t, `
[[task]]
name = "instant"
path = "C:\\x\\run.bat"

[[task]]
name = "delayed"
path = "C:\\x\\run.bat"
start_delay_sec = 300
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Task("instant").StartDelay; got != 0 {
		t.Fatalf("default start delay = %v, want 0", got)
	}
	if got := cfg.Task("delayed").StartDelay; got != 5*time.Minute {
		t.Fatalf("start delay = %v, want %v", got, 5*time.Minute)
	}
}
