// File:    client.go
// Brief:   CLI commands that talk to the running supervisor's admin API.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.1

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"time"

	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
)

// apiResponse mirrors the admin API JSON envelope.
type apiResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	Data  any    `json:"data"`
}

// callAPI performs one admin API request and decodes the envelope.
func callAPI(cfg *config.Config, method, path string) (*apiResponse, error) {
	req, err := http.NewRequest(method, "http://"+cfg.Settings.APIAddr+path, nil)
	if err != nil {
		return nil, err
	}
	if cfg.Settings.APIToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Settings.APIToken)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach supervisor at %s (is it running?): %w", cfg.Settings.APIAddr, err)
	}
	defer resp.Body.Close()

	var env apiResponse
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("bad response from supervisor (http %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || !env.OK {
		msg := env.Error
		if msg == "" {
			msg = fmt.Sprintf("http %d", resp.StatusCode)
		}
		return &env, fmt.Errorf("%s", msg)
	}
	return &env, nil
}

// loadClientConfig reads the config to find API addr/token.
func loadClientConfig(fs *flag.FlagSet, args []string) *config.Config {
	cfgPath := resolveConfigPath(fs, args)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fatal("%v", err)
	}
	return cfg
}

// cmdStatus prints the task table.
func cmdStatus(args []string) {
	cfg := loadClientConfig(flag.NewFlagSet("status", flag.ExitOnError), args)
	env, err := callAPI(cfg, http.MethodGet, "/api/status")
	if err != nil {
		fatal("%v", err)
	}
	raw, err := json.Marshal(env.Data)
	if err != nil {
		fatal("encode status: %v", err)
	}
	var statuses []core.AppStatus
	if err := json.Unmarshal(raw, &statuses); err != nil {
		fatal("decode status: %v", err)
	}
	fmt.Printf("%-16s %-10s %8s %9s %10s  %s\n", "NAME", "STATE", "PID", "RESTARTS", "UPTIME", "NOTE")
	for _, st := range statuses {
		note := st.LastError
		if st.LastExit != nil {
			if note != "" {
				note = fmt.Sprintf("last exit %d, %s", *st.LastExit, note)
			} else {
				note = fmt.Sprintf("last exit %d", *st.LastExit)
			}
		}
		uptime := ""
		if st.UptimeSec > 0 {
			uptime = formatUptime(st.UptimeSec)
		}
		pid := "-"
		if st.PID != 0 {
			pid = fmt.Sprintf("%d", st.PID)
		}
		fmt.Printf("%-16s %-10s %8s %9d %10s  %s\n",
			st.Name, st.State, pid, st.Restarts, uptime, note)
	}
}

// cmdTask runs start/stop/restart for one task.
// Usage: supervisor <action> [-config PATH] NAME — the flag may also be
// given after the task name.
func cmdTask(action string, args []string) {
	cfgFlag, rest := extractConfigFlag(args)
	if len(rest) < 1 || rest[0] == "" {
		fatal("usage: supervisor %s [-config PATH] NAME", action)
	}
	name := rest[0]
	cfgPath := cfgFlag
	if cfgPath == "" {
		cfgPath = defaultConfigPath()
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fatal("%v", err)
	}

	path := fmt.Sprintf("/api/%s/%s", action, name)
	if _, err := callAPI(cfg, http.MethodPost, path); err != nil {
		fatal("%s %s: %v", action, name, err)
	}
	fmt.Printf("%s %s: ok\n", action, name)
}

// extractConfigFlag pulls "-config VALUE" out of args in any position
// (flag.Parse stops at the first non-flag argument, so a trailing
// -config after the task name would otherwise be ignored).
func extractConfigFlag(args []string) (cfgPath string, rest []string) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-config", "--config":
			if i+1 < len(args) {
				cfgPath = args[i+1]
				i++
				continue
			}
			fatal("-config requires a value")
		}
		rest = append(rest, args[i])
	}
	return cfgPath, rest
}

// cmdReload asks the supervisor to re-read the config now.
func cmdReload(args []string) {
	cfg := loadClientConfig(flag.NewFlagSet("reload", flag.ExitOnError), args)
	if _, err := callAPI(cfg, http.MethodPost, "/api/reload"); err != nil {
		fatal("reload: %v", err)
	}
	fmt.Println("reload: ok")
}

// formatUptime renders uptime in a compact human form.
func formatUptime(sec float64) string {
	d := time.Duration(sec) * time.Second
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
}
