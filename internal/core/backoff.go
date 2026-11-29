// File:    backoff.go
// Brief:   Restart delay computation and crash-window tracking (pure logic).
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package core

import "time"

// NextDelay computes the delay before the next restart attempt.
// attempt counts consecutive crashes (0 = first restart).
// A multiplier of <= 1 keeps the delay fixed; max caps the growth.
func NextDelay(base time.Duration, mult float64, max time.Duration, attempt int) time.Duration {
	if base <= 0 {
		base = time.Second
	}
	if mult <= 1 || attempt <= 0 {
		return base
	}
	d := base
	for i := 0; i < attempt; i++ {
		d = time.Duration(float64(d) * mult)
		if max > 0 && d >= max {
			return max
		}
	}
	return d
}

// CrashTracker counts crashes inside a sliding window and detects stability.
// Not safe for concurrent use: the owning runner serializes access.
type CrashTracker struct {
	startedAt time.Time // last process start
	crashes   []time.Time
}

// OnStart records a fresh process start.
func (t *CrashTracker) OnStart(now time.Time) {
	t.startedAt = now
}

// OnCrash records a crash and returns the number of crashes that happened
// inside the sliding window ending at now.
func (t *CrashTracker) OnCrash(now time.Time, window time.Duration) int {
	t.crashes = append(t.crashes, now)
	if window > 0 {
		cutoff := now.Add(-window)
		keep := 0
		for ; keep < len(t.crashes) && t.crashes[keep].Before(cutoff); keep++ {
		}
		t.crashes = append(t.crashes[:0], t.crashes[keep:]...)
	}
	return len(t.crashes)
}

// StableReset clears the crash counter when the process was up longer than
// stableAfter. Reports whether a reset happened.
func (t *CrashTracker) StableReset(now time.Time, stableAfter time.Duration) bool {
	if t.startedAt.IsZero() || stableAfter <= 0 {
		return false
	}
	if now.Sub(t.startedAt) >= stableAfter {
		t.crashes = t.crashes[:0]
		return true
	}
	return false
}
