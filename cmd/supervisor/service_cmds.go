// File:    service_cmds.go
// Brief:   Service lifecycle and console-mode commands.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.1

package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"

	"pysupervisor/internal/config"
	"pysupervisor/internal/runtime"
	"pysupervisor/internal/winsvc"
)

// cmdInstall registers the service and starts it immediately.
func cmdInstall(args []string) {
	cfgPath := resolveConfigPath(flag.NewFlagSet("install", flag.ExitOnError), args)

	exe, err := os.Executable()
	if err != nil {
		fatal("resolve executable path: %v", err)
	}
	// Validate the config before wiring it into the service.
	if _, err := config.Load(cfgPath); err != nil {
		fatal("%v", err)
	}
	if err := winsvc.Install(exe); err != nil {
		fatal("%v", err)
	}
	if err := winsvc.StartService(); err != nil {
		fmt.Printf("service installed but not started: %v\n", err)
		fmt.Printf("try: net start %s\n", winsvc.Name)
		os.Exit(1)
	}
	fmt.Printf("service %s installed and started\nconfig: %s\n", winsvc.Name, cfgPath)
}

// cmdUninstall stops and removes the service.
func cmdUninstall() {
	if err := winsvc.Uninstall(); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("service %s uninstalled\n", winsvc.Name)
}

// runService serves the SCM contract; called when the process is started
// by the service control manager.
func runService(cfgPath string) {
	if err := winsvc.Run(cfgPath); err != nil {
		fatal("service run failed: %v", err)
	}
}

// cmdConsole runs the supervisor in the foreground for testing.
func cmdConsole(args []string) {
	cfgPath := resolveConfigPath(flag.NewFlagSet("console", flag.ExitOnError), args)

	rt, err := runtime.Boot(cfgPath, runtime.BootModeConsole)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Println("console mode: press Ctrl+C to stop")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
	rt.Shutdown()
	fmt.Println("stopped")
}
