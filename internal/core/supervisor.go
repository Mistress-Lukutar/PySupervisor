// File:    supervisor.go
// Brief:   Registry of task runners, lifecycle control and config reload.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.2

package core

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pysupervisor/internal/config"
	"pysupervisor/internal/logw"
)

// Supervisor owns all task runners and the supervisor log.
type Supervisor struct {
	cfgPath string

	mu      sync.Mutex
	cfg     *config.Config
	runners map[string]*Runner
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	stopped bool

	log *logw.Rotator // supervisor.log
}

// New creates runners for every configured task. Nothing is launched until
// Start is called. Tasks disabled in the config are parked immediately.
func New(cfg *config.Config) (*Supervisor, error) {
	log, err := logw.New(
		filepath.Join(cfg.Settings.LogDir, "supervisor.log"),
		cfg.Settings.LogFileMax, cfg.Settings.LogFileKeep,
	)
	if err != nil {
		return nil, fmt.Errorf("open supervisor log: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Supervisor{
		cfgPath: cfg.Path,
		cfg:     cfg,
		runners: make(map[string]*Runner, len(cfg.Tasks)),
		ctx:     ctx,
		cancel:  cancel,
		log:     log,
	}
	for _, t := range cfg.Tasks {
		s.runners[t.Name] = s.newRunner(t)
	}
	return s, nil
}

// newRunner creates a runner with its own task log; a task log failure
// degrades to the shared supervisor log instead of failing the task.
func (s *Supervisor) newRunner(t *config.Task) *Runner {
	path := filepath.Join(s.cfg.Settings.LogDir, t.Name+".log")
	rlog, err := logw.New(path, s.cfg.Settings.LogFileMax, s.cfg.Settings.LogFileKeep)
	if err != nil {
		s.logf("task %q: cannot open task log %q (%v); falling back to supervisor.log",
			t.Name, path, err)
		rlog = s.log
	}
	return NewRunner(*t, rlog)
}

// Start launches the loop goroutine of every runner. Enabled tasks start
// their applications immediately.
func (s *Supervisor) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	for _, r := range s.runners {
		s.spawnLoopLocked(r)
	}
	s.logf("supervisor started: %d task(s) from %s", len(s.runners), s.cfgPath)
}

// Stop cancels all runners and waits for their loops to finish.
// Running child trees are terminated through their job objects.
func (s *Supervisor) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	cancel := s.cancel
	runners := make([]*Runner, 0, len(s.runners))
	for _, r := range s.runners {
		runners = append(runners, r)
	}
	s.mu.Unlock()

	cancel()
	s.wg.Wait()
	for _, r := range runners {
		r.closeLog()
	}
	s.logf("supervisor stopped")
	s.log.Close()
}

// Status returns a snapshot of every task sorted by name.
func (s *Supervisor) Status() []AppStatus {
	s.mu.Lock()
	runners := make([]*Runner, 0, len(s.runners))
	for _, r := range s.runners {
		runners = append(runners, r)
	}
	s.mu.Unlock()

	sort.Slice(runners, func(i, j int) bool {
		return runners[i].task.Name < runners[j].task.Name
	})
	out := make([]AppStatus, 0, len(runners))
	for _, r := range runners {
		out = append(out, r.Snapshot())
	}
	return out
}

// Tasks returns the current configuration of every task, sorted by name.
func (s *Supervisor) Tasks() []config.Task {
	s.mu.Lock()
	tasks := make([]config.Task, 0, len(s.cfg.Tasks))
	for _, t := range s.cfg.Tasks {
		tasks = append(tasks, *t) // defensive copy
	}
	s.mu.Unlock()

	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].Name < tasks[j].Name
	})
	return tasks
}

// StartTask starts a task on demand. Starting a running task is a no-op.
func (s *Supervisor) StartTask(name string) error {
	r := s.runnerByName(name)
	if r == nil {
		return fmt.Errorf("unknown task %q", name)
	}
	return r.request(cmdStart)
}

// StopTask stops a task; it stays parked until an explicit start.
func (s *Supervisor) StopTask(name string) error {
	r := s.runnerByName(name)
	if r == nil {
		return fmt.Errorf("unknown task %q", name)
	}
	return r.request(cmdStop)
}

// RestartTask restarts a task, resetting its crash counters.
func (s *Supervisor) RestartTask(name string) error {
	r := s.runnerByName(name)
	if r == nil {
		return fmt.Errorf("unknown task %q", name)
	}
	return r.request(cmdRestart)
}

// Reload re-reads the config file and applies task-level changes:
// added tasks start, removed tasks stop, changed tasks restart.
// Settings changes are reported but take effect only after a restart.
// On a config error the current configuration stays active.
func (s *Supervisor) Reload() error {
	newCfg, err := config.Load(s.cfgPath)
	if err != nil {
		s.logf("reload failed, keeping previous config: %v", err)
		return fmt.Errorf("reload config: %w", err)
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return fmt.Errorf("supervisor is stopped")
	}
	oldCfg := s.cfg

	oldByName := make(map[string]*config.Task, len(oldCfg.Tasks))
	for _, t := range oldCfg.Tasks {
		oldByName[t.Name] = t
	}
	newByName := make(map[string]*config.Task, len(newCfg.Tasks))
	for _, t := range newCfg.Tasks {
		newByName[t.Name] = t
	}

	var added, changed, removed []string
	for name, ot := range oldByName {
		nt, ok := newByName[name]
		if !ok {
			removed = append(removed, name)
			continue
		}
		if !ot.Equal(nt) {
			changed = append(changed, name)
		}
	}
	for name := range newByName {
		if _, ok := oldByName[name]; !ok {
			added = append(added, name)
		}
	}

	for _, name := range removed {
		if r, ok := s.runners[name]; ok {
			r.cancelLoop()
			delete(s.runners, name)
		}
	}
	for _, name := range changed {
		if r, ok := s.runners[name]; ok {
			r.cancelLoop()
			delete(s.runners, name)
		}
	}
	for _, t := range newCfg.Tasks {
		// Re-created here: added tasks and changed tasks were deleted above.
		if s.runners[t.Name] == nil {
			r := s.newRunner(t)
			s.runners[t.Name] = r
			s.spawnLoopLocked(r)
		}
	}
	s.cfg = newCfg
	s.mu.Unlock()

	if !oldCfg.SettingsEqual(newCfg) {
		s.logf("reload: [supervisor] settings changed; they take effect after a service restart")
	}
	if len(added) == 0 && len(removed) == 0 && len(changed) == 0 {
		s.logf("reload: no task changes")
		return nil
	}
	s.logf("reload: added=[%s] changed=[%s] removed=[%s]",
		strings.Join(added, ", "), strings.Join(changed, ", "), strings.Join(removed, ", "))
	return nil
}

// runnerByName looks up a runner without exposing the map.
func (s *Supervisor) runnerByName(name string) *Runner {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runners[name]
}

// spawnLoopLocked starts a runner loop goroutine; caller must hold s.mu.
func (s *Supervisor) spawnLoopLocked(r *Runner) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		r.Loop(s.ctx)
	}()
}

// logf appends a timestamped line to supervisor.log.
// A failed log write is not fatal here: the supervisor log is the failure site.
func (s *Supervisor) logf(format string, args ...any) {
	line := fmt.Sprintf("[%s] [supervisor] %s\n",
		time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	_, _ = s.log.Write([]byte(line))
}

// LogAPIFailure records an admin API failure. The supervisor must survive
// a dead API, but the fact has to be visible in the log.
func (s *Supervisor) LogAPIFailure(err error) {
	s.logf("admin api: %v", err)
}

// LogAdminAction records a config mutation made through the admin API,
// giving every externally driven change an audit trail in supervisor.log.
func (s *Supervisor) LogAdminAction(format string, args ...any) {
	s.logf("admin api: "+format, args...)
}
