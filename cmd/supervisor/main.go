// File:    main.go
// Brief:   CLI entry point: subcommand dispatch for the supervisor binary.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.1

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/svc"
)

// version follows semantic versioning; bump on every functional change.
const version = "v0.1.0"

const usage = `PySupervisor %s — keeps Python/bat scripts alive on Windows.

Control the supervisor itself:
  install [-config PATH]   register and start the Windows service (elevated shell)
  uninstall                stop and remove the service (elevated shell)
  console [-config PATH]   run in the foreground for testing (Ctrl+C stops)

Control tasks (talk to the running supervisor's admin API):
  status                   show all tasks and their states
  start NAME               start a task
  stop NAME                stop a task
  restart NAME             restart a task
  reload [-config PATH]    reload the config file now
  check [-config PATH]     validate a config file and task paths, then exit

Config file: supervisor.toml next to the exe by default (-config overrides).
`

func main() {
	if len(os.Args) < 2 {
		// No arguments: SCM starts the exe directly. Auto-detect that
		// context instead of requiring an "run" subcommand.
		if isService, _ := svc.IsWindowsService(); isService {
			runService(defaultConfigPath())
			return
		}
		fmt.Printf(usage, version)
		os.Exit(2)
	}

	switch os.Args[1] {
	case "install":
		cmdInstall(os.Args[2:])
	case "uninstall":
		cmdUninstall()
	case "console":
		cmdConsole(os.Args[2:])
	case "status":
		cmdStatus(os.Args[2:])
	case "start", "stop", "restart":
		cmdTask(os.Args[1], os.Args[2:])
	case "reload":
		cmdReload(os.Args[2:])
	case "check":
		cmdCheck(os.Args[2:])
	case "help", "-h", "--help":
		fmt.Printf(usage, version)
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		fmt.Printf(usage, version)
		os.Exit(2)
	}
}

// defaultConfigPath resolves supervisor.toml next to the executable.
func defaultConfigPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "supervisor.toml"
	}
	return filepath.Join(filepath.Dir(exe), "supervisor.toml")
}

// resolveConfigPath declares the -config flag on fs, parses args and
// returns the flag value or the default (supervisor.toml next to the exe).
func resolveConfigPath(fs *flag.FlagSet, args []string) string {
	p := fs.String("config", "", "path to supervisor.toml (default: next to the exe)")
	_ = fs.Parse(args)
	if *p == "" {
		return defaultConfigPath()
	}
	return *p
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}
