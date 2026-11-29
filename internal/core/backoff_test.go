// File:    backoff_test.go
// Brief:   Unit tests for restart delay and crash-window logic.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package core

import (
	"testing"
	"time"
)

func TestNextDelayFixed(t *testing.T) {
	// mult = 1 -> fixed delay regardless of attempt.
	for _, attempt := range []int{0, 1, 5, 20} {
		if got := NextDelay(5*time.Second, 1, 60*time.Second, attempt); got != 5*time.Second {
			t.Fatalf("fixed delay attempt=%d: got %v", attempt, got)
		}
	}
}

func TestNextDelayGrows(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{0, 5 * time.Second},
		{1, 10 * time.Second},
		{2, 20 * time.Second},
		{3, 40 * time.Second},
		{4, 60 * time.Second},  // capped
		{10, 60 * time.Second}, // stays capped
	}
	for _, c := range cases {
		if got := NextDelay(5*time.Second, 2, 60*time.Second, c.attempt); got != c.want {
			t.Fatalf("attempt=%d: got %v, want %v", c.attempt, got, c.want)
		}
	}
}

func TestNextDelayNoCap(t *testing.T) {
	if got := NextDelay(time.Second, 2, 0, 6); got != 64*time.Second {
		t.Fatalf("uncapped delay = %v", got)
	}
}

func TestCrashTrackerWindow(t *testing.T) {
	var tr CrashTracker
	base := time.Now()
	window := time.Minute

	// Three crashes inside the window.
	if n := tr.OnCrash(base, window); n != 1 {
		t.Fatalf("first crash count = %d", n)
	}
	if n := tr.OnCrash(base.Add(10*time.Second), window); n != 2 {
		t.Fatalf("second crash count = %d", n)
	}
	if n := tr.OnCrash(base.Add(20*time.Second), window); n != 3 {
		t.Fatalf("third crash count = %d", n)
	}
	// All three crashes are older than the 1-minute window by t0+2min,
	// so only the new crash remains.
	if n := tr.OnCrash(base.Add(2*time.Minute), window); n != 1 {
		t.Fatalf("after aging out count = %d, want 1", n)
	}
}

func TestCrashTrackerStableReset(t *testing.T) {
	var tr CrashTracker
	base := time.Now()
	tr.OnStart(base)
	tr.OnCrash(base.Add(time.Second), time.Minute)
	tr.OnCrash(base.Add(2*time.Second), time.Minute)

	// Too early: no reset.
	if tr.StableReset(base.Add(3*time.Second), time.Minute) {
		t.Fatalf("must not reset before stable_after")
	}
	// Uptime exceeded stable_after: counter clears.
	if !tr.StableReset(base.Add(2*time.Minute), time.Minute) {
		t.Fatalf("expected stable reset")
	}
	if n := tr.OnCrash(base.Add(2*time.Minute+time.Second), time.Minute); n != 1 {
		t.Fatalf("counter must restart from 1 after reset, got %d", n)
	}
}
