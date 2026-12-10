// File:    runner_test.go
// Brief:   Integration test: runner restarts crashes and hits cooldown.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.1

package core

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"pysupervisor/internal/config"
	"pysupervisor/internal/logw"
)

// dumpLogOnFailure prints the task log when the test fails, which makes
// restart-sequencing failures diagnosable from the test output.
func dumpLogOnFailure(t *testing.T, rlog *logw.Rotator, path string) {
	t.Helper()
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		_ = rlog.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Logf("task log unreadable: %v", err)
			return
		}
		t.Logf("task log:\n%s", data)
	})
}

// TestRunnerCrashLoopCooldown launches a real bat that exits instantly and
// verifies the state machine: running -> backoff restarts -> cooldown.
func TestRunnerCrashLoopCooldown(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("integration test requires Windows")
	}
	crasher, err := filepath.Abs(filepath.Join("..", "..", "testdata", "crasher.bat"))
	if err != nil {
		t.Fatalf("resolve crasher path: %v", err)
	}

	dir := t.TempDir()
	logPath := filepath.Join(dir, "t.log")
	rlog, err := logw.New(logPath, 1<<20, 1)
	if err != nil {
		t.Fatalf("open task log: %v", err)
	}
	defer rlog.Close()
	dumpLogOnFailure(t, rlog, logPath)

	task := config.Task{
		Name:          "test-crasher",
		Path:          crasher,
		Enabled:       true,
		RestartDelay:  50 * time.Millisecond,
		BackoffMult:   1,
		BackoffMax:    time.Second,
		MaxRestarts:   3, // cooldown after 3 crashes in the window
		RestartWindow: time.Minute,
		StableAfter:   time.Hour, // counter never resets during the test
		Cooldown:      time.Minute,
	}
	r := NewRunner(task, rlog)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Loop(ctx)

	deadline := time.Now().Add(15 * time.Second)
	for {
		st := r.Snapshot()
		if st.State == StateCooldown {
			if st.Restarts < 3 {
				t.Fatalf("cooldown after only %d restarts", st.Restarts)
			}
			return // success: crash loop detected
		}
		if st.State == StateRunning && st.UptimeSec > 5 {
			t.Fatalf("instant-exit task stayed running: %+v", st)
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not reach cooldown in time; last state %+v", st)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestRunnerManualStopStayParked verifies that a user stop parks the task
// and a later start revives it.
func TestRunnerManualStopStayParked(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("integration test requires Windows")
	}
	healthy, err := filepath.Abs(filepath.Join("..", "..", "testdata", "healthy.bat"))
	if err != nil {
		t.Fatalf("resolve healthy path: %v", err)
	}

	dir := t.TempDir()
	logPath := filepath.Join(dir, "t.log")
	rlog, err := logw.New(logPath, 1<<20, 1)
	if err != nil {
		t.Fatalf("open task log: %v", err)
	}
	defer rlog.Close()
	dumpLogOnFailure(t, rlog, logPath)

	task := config.Task{
		Name:          "test-healthy",
		Path:          healthy,
		Enabled:       true,
		RestartDelay:  100 * time.Millisecond,
		MaxRestarts:   0, // unlimited: keep-alive semantics
		RestartWindow: time.Minute,
		StableAfter:   time.Minute,
		Cooldown:      time.Minute,
	}
	r := NewRunner(task, rlog)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Loop(ctx)

	waitState(t, r, StateRunning, 10*time.Second)

	if err := r.request(cmdStop); err != nil {
		t.Fatalf("stop: %v", err)
	}
	waitState(t, r, StateStopped, 5*time.Second)

	// The stopped task must stay parked (no restarts) while idle.
	time.Sleep(500 * time.Millisecond)
	if st := r.Snapshot(); st.State != StateStopped {
		t.Fatalf("parked task changed state to %s", st.State)
	}

	if err := r.request(cmdStart); err != nil {
		t.Fatalf("start: %v", err)
	}
	waitState(t, r, StateRunning, 10*time.Second)
}

// TestRunnerStartDelay verifies the delayed first start: the runner waits in
// StateDelayed until the delay elapses and then launches; an explicit start
// skips the remaining wait; a stop during the wait parks without launching.
func TestRunnerStartDelay(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("integration test requires Windows")
	}
	healthy, err := filepath.Abs(filepath.Join("..", "..", "testdata", "healthy.bat"))
	if err != nil {
		t.Fatalf("resolve healthy path: %v", err)
	}

	// newRunner builds a runner with its own temp task log; the log is
	// closed at cleanup (Close is idempotent, dumpLogOnFailure may close it
	// earlier on failure).
	newRunner := func(name string, startDelay time.Duration) (*Runner, *logw.Rotator, string) {
		dir := t.TempDir()
		logPath := filepath.Join(dir, name+".log")
		rlog, err := logw.New(logPath, 1<<20, 1)
		if err != nil {
			t.Fatalf("open task log: %v", err)
		}
		t.Cleanup(func() { _ = rlog.Close() })
		dumpLogOnFailure(t, rlog, logPath)
		task := config.Task{
			Name:          name,
			Path:          healthy,
			Enabled:       true,
			StartDelay:    startDelay,
			RestartDelay:  100 * time.Millisecond,
			MaxRestarts:   0, // unlimited: keep-alive semantics
			RestartWindow: time.Minute,
			StableAfter:   time.Minute,
			Cooldown:      time.Minute,
		}
		return NewRunner(task, rlog), rlog, logPath
	}

	// 1) The delay holds the launch, then the timer fires and it starts.
	r1, _, _ := newRunner("test-delay-start", 300*time.Millisecond)
	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	go r1.Loop(ctx1)

	waitState(t, r1, StateDelayed, 5*time.Second)
	if st := r1.Snapshot(); st.NextRestartAt == nil {
		t.Fatal("expected NextRestartAt to be set while delayed")
	}
	waitState(t, r1, StateRunning, 5*time.Second)

	// 2) An explicit start skips the remaining delay.
	r2, _, _ := newRunner("test-delay-skip", 10*time.Second)
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	go r2.Loop(ctx2)

	waitState(t, r2, StateDelayed, 5*time.Second)
	if err := r2.request(cmdStart); err != nil {
		t.Fatalf("start during delay: %v", err)
	}
	waitState(t, r2, StateRunning, 5*time.Second)

	// 3) A stop during the delay parks the task without launching.
	r3, _, _ := newRunner("test-delay-stop", 400*time.Millisecond)
	ctx3, cancel3 := context.WithCancel(context.Background())
	defer cancel3()
	go r3.Loop(ctx3)

	waitState(t, r3, StateDelayed, 5*time.Second)
	if err := r3.request(cmdStop); err != nil {
		t.Fatalf("stop during delay: %v", err)
	}
	waitState(t, r3, StateStopped, 5*time.Second)
	// The original delay deadline passes: the task must stay parked.
	time.Sleep(600 * time.Millisecond)
	if st := r3.Snapshot(); st.State != StateStopped {
		t.Fatalf("stopped task launched after the delay elapsed: %s", st.State)
	}
}

// waitState polls until the runner reaches the wanted state.
func waitState(t *testing.T, r *Runner, want State, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if st := r.Snapshot(); st.State == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %s not reached in %s; last %+v", want, timeout, r.Snapshot())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestRunnerNextRestartAt verifies that nextRestart is exposed in Snapshot()
// while the runner is in backoff or cooldown, and cleared after a user stop.
func TestRunnerNextRestartAt(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "t.log")
	rlog, err := logw.New(logPath, 1<<20, 1)
	if err != nil {
		t.Fatalf("open task log: %v", err)
	}
	defer rlog.Close()

	task := config.Task{
		Name:         "t",
		Path:         `C:\__definitely_missing__\x.py`,
		Enabled:      true,
		RestartDelay: 50 * time.Millisecond,
	}
	r := NewRunner(task, rlog)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Loop(ctx)

	// Poll until the runner enters backoff (launch fails immediately).
	var st AppStatus
	pollDone := make(chan struct{})
	go func() {
		for {
			st = r.Snapshot()
			if st.State == StateBackoff {
				close(pollDone)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	select {
	case <-pollDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("did not reach backoff in time; last state %+v", st)
	}

	if st.NextRestartAt == nil {
		t.Fatal("expected NextRestartAt to be non-nil in backoff")
	}
	if !st.NextRestartAt.After(time.Now()) {
		t.Fatal("expected NextRestartAt to be in the future")
	}

	// Send stop while in backoff; verify "stopping" flag and that NextRestartAt clears.
	if err := r.request(cmdStop); err != nil {
		t.Fatalf("stop: %v", err)
	}

	stopDone := make(chan struct{})
	go func() {
		for {
			st = r.Snapshot()
			if st.State == StateStopped {
				close(stopDone)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	select {
	case <-stopDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("did not reach stopped in time; last state %+v", st)
	}

	if st.NextRestartAt != nil {
		t.Fatal("expected NextRestartAt to be nil after stop")
	}
}
