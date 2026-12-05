// File:    runtime_test.go
// Brief:   Regression tests for boot orchestration internals.
// Author:  Mistress-Lukutar
// Date:    2026-12-05
// Version: v0.1.0

package runtime

import "testing"

// TestSingleInstanceMutexName pins the global mutex name: a mixed-version
// fleet (old service + new binary) must still collide on the same mutex,
// so even an "innocent" whitespace change would break the invariant.
func TestSingleInstanceMutexName(t *testing.T) {
	const want = `Global\PySupervisorSingleInstance`
	if singleInstanceMutexName != want {
		t.Fatalf("singleInstanceMutexName = %q, want %q", singleInstanceMutexName, want)
	}
}
