// File:    launch.go
// Brief:   Builds launch specifications from task config (py/bat/vbs/exe).
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package proc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"pysupervisor/internal/config"
)

// SpecForTask converts a validated task config into a concrete launch spec:
//   - .py      -> interpreter (explicit, venv in cwd, or PATH) + script
//   - .bat/.cmd-> cmd.exe /c with the outer-quote trick for spaced paths
//   - .vbs/.js -> wscript.exe
//   - other    -> executed directly (covers .exe and rare targets)
func SpecForTask(t *config.Task) (Spec, error) {
	cwd := t.EffectiveCwd()
	ext := strings.ToLower(filepath.Ext(t.Path))

	var cmdline string
	switch ext {
	case ".py":
		interp, err := resolveInterpreter(t.Interpreter, cwd)
		if err != nil {
			return Spec{}, fmt.Errorf("task %q: %w", t.Name, err)
		}
		cmdline = joinCommand([]string{interp, t.Path}, t.Args)
	case ".bat", ".cmd":
		// cmd /c needs the whole command wrapped in quotes; when the inner
		// part itself contains quotes (spaced paths) cmd requires the
		// documented outer-quote trick: cmd /c ""C:\a b\run.bat" args".
		inner := syscall.EscapeArg(t.Path)
		if a := joinArgs(t.Args); a != "" {
			inner += " " + a
		}
		cmdline = fmt.Sprintf(`cmd.exe /c "%s"`, inner)
	case ".vbs", ".js":
		cmdline = joinCommand([]string{"wscript.exe", t.Path}, t.Args)
	default:
		cmdline = joinCommand([]string{t.Path}, t.Args)
	}
	return Spec{CommandLine: cmdline, Cwd: cwd}, nil
}

// resolveInterpreter picks the python executable for a .py task.
func resolveInterpreter(explicit, cwd string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err != nil {
			return "", fmt.Errorf("interpreter %q not found: %w", explicit, err)
		}
		return explicit, nil
	}
	// Prefer a project-local virtual environment.
	for _, sub := range []string{".venv", "venv"} {
		cand := filepath.Join(cwd, sub, "Scripts", "python.exe")
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	return "python.exe", nil // resolved via PATH by CreateProcess
}

// joinCommand quotes every element Windows-style and joins with spaces.
func joinCommand(head []string, args []string) string {
	all := make([]string, 0, len(head)+len(args))
	all = append(all, head...)
	all = append(all, args...)
	return joinArgs(all)
}

// joinArgs quotes args Windows-style and joins with spaces.
func joinArgs(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	return strings.Join(quoted, " ")
}
