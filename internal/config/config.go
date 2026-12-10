// File:    config.go
// Brief:   TOML configuration model, loading and validation.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.1

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/BurntSushi/toml"
)

// Defaults applied when optional fields are omitted in the config file.
const (
	DefaultAPIAddr        = "127.0.0.1:8493"
	DefaultLogDir         = "logs"
	DefaultReloadInterval = 5 * time.Second
	DefaultRestartDelay   = 5 * time.Second
	DefaultBackoffMax     = 60 * time.Second
	DefaultRestartWindow  = 5 * time.Minute
	DefaultStableAfter    = time.Minute
	DefaultCooldown       = 10 * time.Minute
	DefaultLogFileMax     = int64(5 << 20) // 5 MiB per log file
	DefaultLogFileKeep    = 3
)

// taskNameRE restricts task names to filesystem-friendly identifiers,
// because a task name is used as its log file name.
var taskNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// Settings is the validated global [supervisor] section.
type Settings struct {
	LogDir         string        // directory for supervisor.log and task logs
	APIAddr        string        // loopback addr:port of the admin API
	APIToken       string        // optional bearer token for the admin API
	ReloadInterval time.Duration // config hot-reload polling period
	LogFileMax     int64         // per-log-file size cap in bytes
	LogFileKeep    int           // number of rotated log files to keep
}

// Task is the validated configuration of a single supervised application.
type Task struct {
	Name          string        // unique id, also the log file base name
	Path          string        // .py, .bat/.cmd, .vbs/.js or .exe entry point
	Args          []string      // extra command-line arguments
	Cwd           string        // working directory ("" = directory of Path)
	Interpreter   string        // python.exe for .py tasks ("" = auto-detect)
	Enabled       bool          // false = keep configured but stay stopped
	StartDelay    time.Duration // delay before the first launch after supervisor start; 0 = immediate
	RestartDelay  time.Duration // base delay before restarting a crashed task
	BackoffMult   float64       // delay multiplier per consecutive crash, 1 = fixed
	BackoffMax    time.Duration // cap for the grown delay
	MaxRestarts   int           // crashes inside RestartWindow before cooldown; 0 = unlimited
	RestartWindow time.Duration // sliding window for crash counting
	StableAfter   time.Duration // uptime that resets the crash counter
	Cooldown      time.Duration // long pause after a detected crash loop
}

// EffectiveCwd returns the working directory actually used for launches.
func (t *Task) EffectiveCwd() string {
	if t.Cwd != "" {
		return t.Cwd
	}
	return filepath.Dir(t.Path)
}

// Equal reports whether two tasks have identical configuration.
func (t *Task) Equal(o *Task) bool {
	if t == nil || o == nil {
		return t == o
	}
	if t.Name != o.Name || t.Path != o.Path || t.Cwd != o.Cwd ||
		t.Interpreter != o.Interpreter || t.Enabled != o.Enabled {
		return false
	}
	if t.StartDelay != o.StartDelay || t.RestartDelay != o.RestartDelay ||
		t.BackoffMult != o.BackoffMult || t.BackoffMax != o.BackoffMax ||
		t.MaxRestarts != o.MaxRestarts || t.RestartWindow != o.RestartWindow ||
		t.StableAfter != o.StableAfter || t.Cooldown != o.Cooldown {
		return false
	}
	if len(t.Args) != len(o.Args) {
		return false
	}
	for i := range t.Args {
		if t.Args[i] != o.Args[i] {
			return false
		}
	}
	return true
}

// Config is a fully validated configuration file.
type Config struct {
	Path     string   // absolute path of the file it was loaded from
	Settings Settings // global settings
	Tasks    []*Task  // in file order
}

// Task returns the task with the given name, or nil.
func (c *Config) Task(name string) *Task {
	for _, t := range c.Tasks {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// SettingsEqual reports whether global settings are identical.
func (c *Config) SettingsEqual(o *Config) bool {
	return c.Settings == o.Settings
}

// raw decoding shapes: pointer fields distinguish "omitted" from "zero",
// so defaults can be applied during validation.
type rawSettings struct {
	LogDir            string   `toml:"log_dir"`
	APIAddr           string   `toml:"api_addr"`
	APIToken          string   `toml:"api_token"`
	ReloadIntervalSec *float64 `toml:"reload_interval_sec"`
	LogFileMaxMB      *float64 `toml:"log_file_max_mb"`
	LogFileKeep       *int     `toml:"log_file_keep"`
}

type rawTask struct {
	Name             string   `toml:"name"`
	Path             string   `toml:"path"`
	Args             []string `toml:"args"`
	Cwd              string   `toml:"cwd"`
	Interpreter      string   `toml:"interpreter"`
	Enabled          *bool    `toml:"enabled"`
	StartDelaySec    *float64 `toml:"start_delay_sec"`
	RestartDelaySec  *float64 `toml:"restart_delay_sec"`
	BackoffMult      *float64 `toml:"restart_backoff_mult"`
	BackoffMaxSec    *float64 `toml:"restart_max_delay_sec"`
	MaxRestarts      *int     `toml:"max_restarts"`
	RestartWindowSec *float64 `toml:"restart_window_sec"`
	StableAfterSec   *float64 `toml:"stable_after_sec"`
	CooldownSec      *float64 `toml:"cooldown_sec"`
}

// Load reads, decodes and validates a TOML configuration file.
// Relative log_dir resolves against the config file directory.
//
// Returns a descriptive error naming the offending field on any problem.
func Load(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve config path: %w", err)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", abs, err)
	}
	var raw struct {
		Supervisor rawSettings `toml:"supervisor"`
		Task       []*rawTask  `toml:"task"`
	}
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", abs, err)
	}

	cfg := &Config{Path: abs}
	cfg.Settings, err = buildSettings(raw.Supervisor, filepath.Dir(abs))
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	for i, rt := range raw.Task {
		t, err := buildTask(rt)
		if err != nil {
			return nil, err
		}
		if seen[t.Name] {
			return nil, fmt.Errorf("task %d (%q): duplicate task name", i+1, t.Name)
		}
		seen[t.Name] = true
		cfg.Tasks = append(cfg.Tasks, t)
	}
	return cfg, nil
}

// sec converts an optional seconds value with a default.
func sec(v *float64, def time.Duration, name string) (time.Duration, error) {
	if v == nil {
		return def, nil
	}
	if *v < 0 {
		return 0, fmt.Errorf("%s must be >= 0", name)
	}
	return time.Duration(*v * float64(time.Second)), nil
}

func buildSettings(rs rawSettings, cfgDir string) (Settings, error) {
	s := Settings{
		LogDir:      DefaultLogDir,
		APIAddr:     DefaultAPIAddr,
		APIToken:    rs.APIToken,
		LogFileMax:  DefaultLogFileMax,
		LogFileKeep: DefaultLogFileKeep,
	}
	if rs.LogDir != "" {
		s.LogDir = rs.LogDir
	}
	if !filepath.IsAbs(s.LogDir) {
		s.LogDir = filepath.Join(cfgDir, s.LogDir)
	}
	if rs.APIAddr != "" {
		s.APIAddr = rs.APIAddr
	}
	ri, err := sec(rs.ReloadIntervalSec, DefaultReloadInterval, "reload_interval_sec")
	if err != nil {
		return s, err
	}
	if ri <= 0 {
		return s, fmt.Errorf("reload_interval_sec must be > 0")
	}
	s.ReloadInterval = ri
	if rs.LogFileMaxMB != nil {
		if *rs.LogFileMaxMB <= 0 {
			return s, fmt.Errorf("log_file_max_mb must be > 0")
		}
		s.LogFileMax = int64(*rs.LogFileMaxMB * (1 << 20))
	}
	if rs.LogFileKeep != nil {
		if *rs.LogFileKeep < 1 {
			return s, fmt.Errorf("log_file_keep must be >= 1")
		}
		s.LogFileKeep = *rs.LogFileKeep
	}
	return s, nil
}

func buildTask(rt *rawTask) (*Task, error) {
	name := rt.Name
	if name == "" {
		return nil, fmt.Errorf("every task requires a non-empty \"name\"")
	}
	if !taskNameRE.MatchString(name) {
		return nil, fmt.Errorf("task %q: name must match %s (it is used as a file name)", name, taskNameRE)
	}
	if rt.Path == "" {
		return nil, fmt.Errorf("task %q: \"path\" is required", name)
	}
	wrap := func(err error) error {
		return fmt.Errorf("task %q: %w", name, err)
	}

	startDelay, err := sec(rt.StartDelaySec, 0, "start_delay_sec")
	if err != nil {
		return nil, wrap(err)
	}
	delay, err := sec(rt.RestartDelaySec, DefaultRestartDelay, "restart_delay_sec")
	if err != nil {
		return nil, wrap(err)
	}
	if delay <= 0 {
		return nil, wrap(fmt.Errorf("restart_delay_sec must be > 0"))
	}
	window, err := sec(rt.RestartWindowSec, DefaultRestartWindow, "restart_window_sec")
	if err != nil {
		return nil, wrap(err)
	}
	stable, err := sec(rt.StableAfterSec, DefaultStableAfter, "stable_after_sec")
	if err != nil {
		return nil, wrap(err)
	}
	cooldown, err := sec(rt.CooldownSec, DefaultCooldown, "cooldown_sec")
	if err != nil {
		return nil, wrap(err)
	}
	maxDelay := DefaultBackoffMax
	if rt.BackoffMaxSec != nil {
		if *rt.BackoffMaxSec < 0 {
			return nil, wrap(fmt.Errorf("restart_max_delay_sec must be >= 0"))
		}
		maxDelay = time.Duration(*rt.BackoffMaxSec * float64(time.Second))
	}
	mult := 1.0
	if rt.BackoffMult != nil {
		if *rt.BackoffMult < 1 {
			return nil, wrap(fmt.Errorf("restart_backoff_mult must be >= 1"))
		}
		mult = *rt.BackoffMult
	}
	maxRestarts := 5
	if rt.MaxRestarts != nil {
		if *rt.MaxRestarts < 0 {
			return nil, wrap(fmt.Errorf("max_restarts must be >= 0"))
		}
		maxRestarts = *rt.MaxRestarts
	}
	if maxRestarts > 0 && window <= 0 {
		return nil, wrap(fmt.Errorf("restart_window_sec must be > 0 when max_restarts > 0"))
	}
	if cooldown <= 0 {
		return nil, wrap(fmt.Errorf("cooldown_sec must be > 0"))
	}

	enabled := true
	if rt.Enabled != nil {
		enabled = *rt.Enabled
	}
	args := rt.Args
	if args == nil {
		args = []string{}
	}
	return &Task{
		Name:          name,
		Path:          rt.Path,
		Args:          args,
		Cwd:           rt.Cwd,
		Interpreter:   rt.Interpreter,
		Enabled:       enabled,
		StartDelay:    startDelay,
		RestartDelay:  delay,
		BackoffMult:   mult,
		BackoffMax:    maxDelay,
		MaxRestarts:   maxRestarts,
		RestartWindow: window,
		StableAfter:   stable,
		Cooldown:      cooldown,
	}, nil
}
