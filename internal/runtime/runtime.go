// File:    runtime.go
// Brief:   Boot orchestration: config, single instance, API, auto-reload.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"golang.org/x/sys/windows"

	"pysupervisor/internal/api"
	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
)

// singleInstanceMutexName guarantees that only one supervisor process
// (service or console) supervises the same machine's tasks.
const singleInstanceMutexName = `Global\PySupervisorSingleInstance`

// Runtime bundles everything a running supervisor consists of.
// Both the Windows service handler and console mode use Boot/Shutdown.
type Runtime struct {
	Sup    *core.Supervisor
	apiSrv *http.Server

	releaseMutex func()
	stopReload   chan struct{}
	reloadDone   chan struct{}
}

// Boot loads the config, acquires the single-instance mutex, starts the
// supervision core, the admin API and the config auto-reload loop.
func Boot(cfgPath string) (*Runtime, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}

	release, err := acquireSingleInstance()
	if err != nil {
		return nil, err
	}

	sup, err := core.New(cfg)
	if err != nil {
		release()
		return nil, err
	}
	sup.Start()

	apiSrv := api.NewServer(cfg.Settings.APIAddr, cfg.Settings.APIToken, sup)
	go func() {
		// The API failing to listen must not take the supervisor down,
		// but the fact must be visible in the log.
		if err := apiSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			sup.LogAPIFailure(err)
		}
	}()

	rt := &Runtime{
		Sup:          sup,
		apiSrv:       apiSrv,
		releaseMutex: release,
		stopReload:   make(chan struct{}),
		reloadDone:   make(chan struct{}),
	}
	go rt.autoReloadLoop(cfg.Settings.ReloadInterval, cfg.Path)
	return rt, nil
}

// Reload re-reads the config file immediately.
func (rt *Runtime) Reload() error { return rt.Sup.Reload() }

// Status exposes task snapshots.
func (rt *Runtime) Status() []core.AppStatus { return rt.Sup.Status() }

// StartTask starts a task by name.
func (rt *Runtime) StartTask(name string) error { return rt.Sup.StartTask(name) }

// StopTask stops a task by name.
func (rt *Runtime) StopTask(name string) error { return rt.Sup.StopTask(name) }

// RestartTask restarts a task by name.
func (rt *Runtime) RestartTask(name string) error { return rt.Sup.RestartTask(name) }

// Shutdown stops the auto-reload loop, the API and the supervision core.
func (rt *Runtime) Shutdown() {
	close(rt.stopReload)
	<-rt.reloadDone

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = rt.apiSrv.Shutdown(ctx)
	rt.Sup.Stop()
	rt.releaseMutex()
}

// autoReloadLoop re-reads the config file periodically, like the old
// supervisor did, so hand edits apply without any restart.
func (rt *Runtime) autoReloadLoop(interval time.Duration, cfgPath string) {
	defer close(rt.reloadDone)
	var lastMod time.Time
	if info, err := os.Stat(cfgPath); err == nil {
		lastMod = info.ModTime()
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-rt.stopReload:
			return
		case <-ticker.C:
			info, err := os.Stat(cfgPath)
			if err != nil {
				continue // file temporarily missing: keep the old config
			}
			if info.ModTime().Equal(lastMod) {
				continue
			}
			lastMod = info.ModTime()
			// Reload logs failures into supervisor.log itself and keeps
			// the previous config; nothing else to do here.
			_ = rt.Sup.Reload()
		}
	}
}

// acquireSingleInstance creates a global named mutex; a second supervisor
// process must never fight the first one over the same child processes.
func acquireSingleInstance() (release func(), err error) {
	namep, err := windows.UTF16PtrFromString(singleInstanceMutexName)
	if err != nil {
		return nil, fmt.Errorf("mutex name: %w", err)
	}
	h, err := windows.CreateMutex(nil, false, namep)
	if err == windows.ERROR_ALREADY_EXISTS {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return nil, fmt.Errorf("another PySupervisor instance is already running")
	}
	if err != nil {
		return nil, fmt.Errorf("create single-instance mutex: %w", err)
	}
	if h == 0 {
		return nil, fmt.Errorf("create single-instance mutex: invalid handle")
	}
	return func() { _ = windows.CloseHandle(h) }, nil
}
