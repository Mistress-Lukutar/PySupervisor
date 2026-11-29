// File:    check.go
// Brief:   Config validation command: parse config, verify task paths.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package main

import (
	"flag"
	"fmt"
	"os"

	"pysupervisor/internal/config"
)

// cmdCheck validates a config file without starting anything: TOML parse,
// defaults and validation, then existence of every task path.
// Exit code 1 on any problem.
func cmdCheck(args []string) {
	cfgPath := resolveConfigPath(flag.NewFlagSet("check", flag.ExitOnError), args)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("config ok: %s (%d task(s))\n", cfgPath, len(cfg.Tasks))
	problems := 0
	for _, t := range cfg.Tasks {
		if _, err := os.Stat(t.Path); err != nil {
			fmt.Printf("  %-16s PATH MISSING: %s\n", t.Name, t.Path)
			problems++
			continue
		}
		fmt.Printf("  %-16s %s\n", t.Name, t.Path)
	}
	if problems > 0 {
		os.Exit(1)
	}
}
