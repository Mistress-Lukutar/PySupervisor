// File:    runner.go
// Brief:   Per-task supervision state machine (one goroutine per task).
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.3

package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"pysupervisor/internal/config"
	"pysupervisor/internal/logw"
	"pysupervisor/internal/proc"
)

// State is the lifecycle state of a supervised task.
type State string

const (
	StateStopped  State = "stopped" // parked: user-stopped or never started
	StateRunning  State = "running"
	StateDelayed  State = "delayed"  // waiting out start_delay_sec before the first launch
	StateBackoff  State = "backoff"  // waiting for the restart delay
	StateCooldown State = "cooldown" // crash loop detected, long pause
	StateDisabled State = "disabled" // configured with enabled = false
)

type cmdKind int

const (
	cmdStart cmdKind = iota
	cmdStop
	cmdRestart
)

// runnerCmd is a control request from the API layer to the runner loop.
type runnerCmd struct {
	kind cmdKind
	done chan error // buffered size 1; response to the caller
}

// exitReport is delivered by the process exit watcher goroutine.
type exitReport struct {
	proc *proc.Process
	code uint32
}

// AppStatus is a point-in-time snapshot of one task, used by the API.
type AppStatus struct {
	Name      string     `json:"name"`
	State     State      `json:"state"`
	Enabled   bool       `json:"enabled"`
	PID       uint32     `json:"pid,omitempty"`
	Restarts  int64      `json:"restarts"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	UptimeSec float64    `json:"uptime_sec,omitempty"`
	LastExit  *uint32    `json:"last_exit_code,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	Attempt   int        `json:"consecutive_crashes"`
	// NextRestartAt is the scheduled time while in backoff or cooldown, or
	// the scheduled first-start time while in delayed; nil otherwise.
	NextRestartAt *time.Time `json:"next_restart_at,omitempty"`
	// Stopping indicates a user-initiated stop is in flight.
	Stopping bool `json:"stopping,omitempty"`
}

// Runner supervises exactly one task. All externally visible state is
// guarded by mu; the lifecycle itself lives in the Loop goroutine.
//
// The loop goroutine lives for the whole runner lifetime: "parked" is just
// the StateStopped/StateDisabled select branch, never a return. This keeps
// start/stop/start sequences working and request() always answered.
type Runner struct {
	task   config.Task
	log    *logw.Rotator
	cmdCh  chan runnerCmd
	exitCh chan exitReport

	mu        sync.Mutex
	state     State
	pid       uint32
	restarts  int64
	attempt   int // consecutive crashes, drives backoff growth
	lastExit  *uint32
	lastError string
	startedAt time.Time
	ctx       context.Context    // loop context, set when the loop starts
	cancel    context.CancelFunc // cancels the loop

	current     *proc.Process
	tracker     CrashTracker
	userStop    bool
	nextRestart time.Time
}

// NewRunner creates a runner for the task; the runner does nothing until
// its Loop goroutine is started.
func NewRunner(task config.Task, log *logw.Rotator) *Runner {
	r := &Runner{
		task:   task,
		log:    log,
		cmdCh:  make(chan runnerCmd, 8),
		exitCh: make(chan exitReport, 1),
	}
	r.state = StateStopped
	return r
}

// request sends a control command and waits for its result. It aborts with
// an error when the runner loop is shutting down, so callers never hang.
func (r *Runner) request(kind cmdKind) error {
	done := make(chan error, 1)
	r.mu.Lock()
	ctx := r.ctx
	r.mu.Unlock()
	if ctx == nil {
		return fmt.Errorf("task %q runner is not running", r.task.Name)
	}

	select {
	case r.cmdCh <- runnerCmd{kind: kind, done: done}:
	case <-ctx.Done():
		return fmt.Errorf("task %q is shutting down", r.task.Name)
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("task %q is shutting down", r.task.Name)
	}
}

// Snapshot returns the current status for reporting.
func (r *Runner) Snapshot() AppStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := AppStatus{
		Name:      r.task.Name,
		State:     r.state,
		Enabled:   r.task.Enabled,
		PID:       r.pid,
		Restarts:  r.restarts,
		LastExit:  r.lastExit,
		LastError: r.lastError,
		Attempt:   r.attempt,
	}
	if !r.startedAt.IsZero() && r.state == StateRunning {
		t := r.startedAt
		st.StartedAt = &t
		st.UptimeSec = time.Since(t).Seconds()
	}
	st.Stopping = r.userStop
	if (r.state == StateBackoff || r.state == StateCooldown || r.state == StateDelayed) &&
		!r.nextRestart.IsZero() {
		t := r.nextRestart
		st.NextRestartAt = &t
	}
	return st
}

// setCancel stores the loop context; called by the loop itself.
func (r *Runner) setCancel(ctx context.Context, cancel context.CancelFunc) {
	r.mu.Lock()
	r.ctx = ctx
	r.cancel = cancel
	r.mu.Unlock()
}

// cancelLoop cancels the runner loop (config removal or supervisor stop).
func (r *Runner) cancelLoop() {
	r.mu.Lock()
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// closeLog releases the task log. Safe for the shared-log fallback because
// Rotator.Close is idempotent.
func (r *Runner) closeLog() {
	_ = r.log.Close()
}

// Loop drives the state machine until its context is cancelled.
// Exactly one Loop goroutine must exist per runner. The runner registers
// the loop context itself, so it works both under the Supervisor and
// standalone (tests, experiments).
func (r *Runner) Loop(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	r.setCancel(ctx, cancel)
	defer cancel()

	timer := time.NewTimer(0)
	if !timer.Stop() {
		<-timer.C
	}

	if !r.task.Enabled {
		r.setState(StateDisabled)
	} else if d := r.task.StartDelay; d > 0 {
		// Defer the first launch (at boot the network and other services may
		// not be ready yet). An explicit start/restart skips the remaining
		// wait; the delay never applies again within this runner lifetime.
		next := time.Now().Add(d)
		r.setState(StateDelayed)
		r.mu.Lock()
		r.nextRestart = next
		r.mu.Unlock()
		stopTimer(timer)
		timer.Reset(d)
		r.eventf("first start delayed by %s", d)
	} else {
		// Initial launch; failures schedule retry attempts like any crash.
		if err := r.launch(); err != nil {
			r.failLaunch(timer, err)
		}
	}

	for {
		switch r.getState() {
		case StateRunning:
			select {
			case <-ctx.Done():
				r.killCurrent()
				r.setState(StateStopped)
				return
			case c := <-r.cmdCh:
				r.handleCmd(c, timer)
			case rep := <-r.exitCh:
				r.handleExit(rep, timer)
			}
		case StateDelayed:
			select {
			case <-ctx.Done():
				return
			case c := <-r.cmdCh:
				r.handleDelayedCmd(c, timer)
			case <-timer.C:
				// Delay elapsed: launch for the first time. Later restarts
				// follow the normal backoff policy, not the start delay.
				if err := r.launch(); err != nil {
					r.failLaunch(timer, err)
				}
			}
		case StateBackoff, StateCooldown:
			select {
			case <-ctx.Done():
				return
			case c := <-r.cmdCh:
				r.handleCmd(c, timer)
			case <-timer.C:
				if !r.task.Enabled {
					r.setState(StateDisabled)
					continue
				}
				if err := r.launch(); err != nil {
					r.failLaunch(timer, err)
				}
			}
		case StateStopped, StateDisabled:
			select {
			case <-ctx.Done():
				return
			case c := <-r.cmdCh:
				r.handleCmd(c, timer)
			}
		}
	}
}

// handleCmd executes a control command and answers c.done.
func (r *Runner) handleCmd(c runnerCmd, timer *time.Timer) {
	switch c.kind {
	case cmdStart:
		if r.getState() == StateRunning {
			respond(c.done, nil) // already running: idempotent success
			return
		}
		stopTimer(timer)
		r.resetCrashState()
		r.clearUserStop()
		if !r.task.Enabled {
			r.setState(StateDisabled)
			respond(c.done, fmt.Errorf("task %q is disabled in the config", r.task.Name))
			return
		}
		err := r.launch()
		if err != nil {
			r.failLaunch(timer, err)
		}
		respond(c.done, err)
	case cmdStop:
		stopTimer(timer)
		if r.getState() == StateRunning {
			r.userStop = true
			r.killCurrent()
			// The loop stays alive: the upcoming exit report flips the
			// state to stopped and parks the runner.
			respond(c.done, nil)
			return
		}
		r.userStop = false
		r.park()
		respond(c.done, nil)
	case cmdRestart:
		stopTimer(timer)
		if r.getState() == StateRunning {
			r.userStop = true
			r.killCurrent()
			r.awaitExit(5 * time.Second)
		}
		r.userStop = false
		r.resetCrashState()
		if !r.task.Enabled {
			r.setState(StateDisabled)
			respond(c.done, fmt.Errorf("task %q is disabled in the config", r.task.Name))
			return
		}
		err := r.launch()
		if err != nil {
			r.failLaunch(timer, err)
		}
		respond(c.done, err)
	default:
		respond(c.done, nil)
	}
}

// handleDelayedCmd answers commands received while the first launch is still
// waiting out the start delay. Stop parks the task without launching; an
// explicit start or restart skips the remaining wait and launches now.
func (r *Runner) handleDelayedCmd(c runnerCmd, timer *time.Timer) {
	switch c.kind {
	case cmdStop:
		stopTimer(timer)
		r.userStop = false
		r.park()
		respond(c.done, nil)
	case cmdStart, cmdRestart:
		// User-driven: honor the request immediately.
		stopTimer(timer)
		r.resetCrashState()
		r.clearUserStop()
		err := r.launch()
		if err != nil {
			r.failLaunch(timer, err)
		}
		respond(c.done, err)
	default:
		respond(c.done, nil)
	}
}

// handleExit processes a child exit report.
func (r *Runner) handleExit(rep exitReport, timer *time.Timer) {
	r.mu.Lock()
	if r.current != rep.proc {
		// Stale report (e.g. consumed late after a manual restart).
		r.mu.Unlock()
		return
	}
	r.current = nil
	r.pid = 0
	code := rep.code
	r.lastExit = &code
	uptime := time.Since(r.startedAt)
	r.mu.Unlock()

	if r.userStop {
		r.userStop = false
		r.park()
		r.eventf("stopped by user (exit code %d)", code)
		return
	}
	r.afterFailure(timer, fmt.Sprintf("exited with code %d after %s", code, uptime.Round(time.Second)))
}

// awaitExit blocks until the current process exit report arrives or the
// grace period elapses. Called from the loop goroutine only.
func (r *Runner) awaitExit(grace time.Duration) {
	select {
	case rep := <-r.exitCh:
		r.mu.Lock()
		if r.current == rep.proc {
			r.current = nil
			r.pid = 0
			r.lastExit = &rep.code
		}
		r.mu.Unlock()
	case <-time.After(grace):
		// TerminateJobObject kills the tree promptly; this is a safety net.
		r.eventf("stop grace period elapsed")
	}
}

// park moves the runner into its idle state (stopped, or disabled when the
// config says so).
func (r *Runner) park() {
	if r.task.Enabled {
		r.setState(StateStopped)
	} else {
		r.setState(StateDisabled)
	}
}

// launch starts the child process and switches to running on success.
func (r *Runner) launch() error {
	spec, err := proc.SpecForTask(&r.task)
	if err != nil {
		return err
	}
	// Child stdout/stderr stream into the task log. The Rotator is
	// mutex-guarded, so two drain goroutines are safe.
	spec.Stdout = r.log
	spec.Stderr = r.log
	p, err := proc.Start(spec)
	if err != nil {
		return err
	}
	now := time.Now()
	r.mu.Lock()
	r.current = p
	r.pid = p.Pid
	r.startedAt = now
	r.lastError = ""
	r.state = StateRunning
	r.nextRestart = time.Time{}
	r.mu.Unlock()
	r.tracker.OnStart(now)
	r.eventf("started pid %d: %s", p.Pid, spec.CommandLine)

	go func() {
		code, werr := p.Wait()
		p.Close()
		if werr != nil {
			// Wait itself failed; treat as a crash with code 1 so the
			// restart policy still applies.
			code = 1
		}
		r.exitCh <- exitReport{proc: p, code: code}
	}()
	return nil
}

// failLaunch records a failed launch and schedules a retry.
func (r *Runner) failLaunch(timer *time.Timer, err error) {
	r.mu.Lock()
	r.lastError = err.Error()
	r.mu.Unlock()
	r.afterFailure(timer, "launch failed: "+err.Error())
}

// afterFailure applies crash bookkeeping and schedules the next attempt
// (backoff, or cooldown when the crash loop threshold is exceeded).
func (r *Runner) afterFailure(timer *time.Timer, reason string) {
	now := time.Now()
	r.tracker.StableReset(now, r.task.StableAfter)
	n := r.tracker.OnCrash(now, r.task.RestartWindow)
	r.mu.Lock()
	r.attempt++
	r.restarts++
	r.mu.Unlock()

	var delay time.Duration
	if r.task.MaxRestarts > 0 && n >= r.task.MaxRestarts {
		delay = r.task.Cooldown
		r.setState(StateCooldown)
		r.eventf("%s (crashes in window: %d) — crash loop, cooling down for %s",
			reason, n, delay)
	} else {
		delay = NextDelay(r.task.RestartDelay, r.task.BackoffMult, r.task.BackoffMax, r.attempt)
		r.setState(StateBackoff)
		r.eventf("%s (crashes in window: %d) — restart in %s (attempt %d)",
			reason, n, delay, r.attempt)
	}
	stopTimer(timer)
	timer.Reset(delay)
	r.mu.Lock()
	r.nextRestart = now.Add(delay)
	r.mu.Unlock()
}

func (r *Runner) killCurrent() {
	r.mu.Lock()
	p := r.current
	r.mu.Unlock()
	if p != nil {
		// Kills the whole child tree via the job object.
		_ = p.Terminate(1)
	}
}

func (r *Runner) resetCrashState() {
	r.mu.Lock()
	r.attempt = 0
	r.mu.Unlock()
	r.tracker = CrashTracker{}
}

func (r *Runner) clearUserStop() {
	r.mu.Lock()
	r.userStop = false
	r.mu.Unlock()
}

func (r *Runner) setState(s State) {
	r.mu.Lock()
	r.state = s
	if s != StateBackoff && s != StateCooldown {
		r.nextRestart = time.Time{}
	}
	r.mu.Unlock()
}

func (r *Runner) getState() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

// eventf appends a timestamped supervisor event to the task log.
// A failed log write is not fatal here: the task log is the failure site.
func (r *Runner) eventf(format string, args ...any) {
	line := fmt.Sprintf("[%s] [supervisor] %s\n",
		time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	_, _ = r.log.Write([]byte(line))
}

// respond delivers a result to an optional buffered response channel.
func respond(done chan error, err error) {
	if done != nil {
		done <- err
	}
}

func stopTimer(t *time.Timer) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
}
