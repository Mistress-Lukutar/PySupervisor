// File:    runtime.go
// Brief:   Boot orchestration: config, single instance, API, auto-reload.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.3

package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"pysupervisor/internal/api"
	"pysupervisor/internal/config"
	"pysupervisor/internal/core"
	"pysupervisor/internal/version"
)

// singleInstanceMutexName guarantees that only one supervisor process
// (service or console) supervises the same machine's tasks.
const singleInstanceMutexName = `Global\PySupervisorSingleInstance`

// Boot mode recorded by Boot, exposed via Meta for the web panel.
const (
	BootModeService = "service"
	BootModeConsole = "console"
)

// Runtime bundles everything a running supervisor consists of.
// Both the Windows service handler and console mode use Boot/Shutdown.
type Runtime struct {
	Sup    *core.Supervisor
	apiSrv *http.Server

	cfgPath  string
	bootMode string
	settings config.Settings
	editMu   sync.Mutex

	releaseMutex func()
	stopReload   chan struct{}
	reloadDone   chan struct{}
}

// Runtime implements the admin API backend.
var _ api.Backend = (*Runtime)(nil)

// Boot loads the config, acquires the single-instance mutex, starts the
// supervision core, the admin API and the config auto-reload loop.
func Boot(cfgPath string, mode string) (*Runtime, error) {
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

	rt := &Runtime{
		Sup:          sup,
		cfgPath:      cfg.Path,
		bootMode:     mode,
		settings:     cfg.Settings,
		releaseMutex: release,
		stopReload:   make(chan struct{}),
		reloadDone:   make(chan struct{}),
	}

	apiSrv := api.NewServer(cfg.Settings.APIAddr, cfg.Settings.APIToken, rt)
	rt.apiSrv = apiSrv

	go func() {
		// The API failing to listen must not take the supervisor down,
		// but the fact must be visible in the log.
		if err := apiSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			sup.LogAPIFailure(err)
		}
	}()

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

// Tasks returns the current configuration of every task, sorted by name.
func (rt *Runtime) Tasks() []config.Task { return rt.Sup.Tasks() }

// AddTask persists a new task block in the config file and reloads.
// The task path is verified to exist before writing.
func (rt *Runtime) AddTask(t config.Task) error {
	if _, err := os.Stat(t.Path); err != nil {
		return fmt.Errorf("task %q: path not found: %w", t.Name, err)
	}
	rt.editMu.Lock()
	defer rt.editMu.Unlock()
	if err := config.ApplyEdit(rt.cfgPath, func(text string) (string, error) {
		return config.InsertTask(text, &t)
	}); err != nil {
		return err
	}
	rt.Sup.LogAdminAction("added task %q (path %q)", t.Name, t.Path)
	return rt.Sup.Reload()
}

// UpdateTask replaces an existing task block in the config file and reloads.
// The task path is verified to exist before writing.
func (rt *Runtime) UpdateTask(t config.Task) error {
	if _, err := os.Stat(t.Path); err != nil {
		return fmt.Errorf("task %q: path not found: %w", t.Name, err)
	}
	rt.editMu.Lock()
	defer rt.editMu.Unlock()
	if err := config.ApplyEdit(rt.cfgPath, func(text string) (string, error) {
		return config.ReplaceTask(text, &t)
	}); err != nil {
		return err
	}
	rt.Sup.LogAdminAction("updated task %q", t.Name)
	return rt.Sup.Reload()
}

// SetTaskEnabled toggles the enabled flag of a task in the config file and reloads.
func (rt *Runtime) SetTaskEnabled(name string, enabled bool) error {
	rt.editMu.Lock()
	defer rt.editMu.Unlock()
	if err := config.ApplyEdit(rt.cfgPath, func(text string) (string, error) {
		return config.SetTaskEnabled(text, name, enabled)
	}); err != nil {
		return err
	}
	rt.Sup.LogAdminAction("set task %q enabled=%v", name, enabled)
	return rt.Sup.Reload()
}

// RemoveTask deletes a task block from the config file and reloads.
func (rt *Runtime) RemoveTask(name string) error {
	rt.editMu.Lock()
	defer rt.editMu.Unlock()
	if err := config.ApplyEdit(rt.cfgPath, func(text string) (string, error) {
		return config.RemoveTaskBlock(text, name)
	}); err != nil {
		return err
	}
	rt.Sup.LogAdminAction("removed task %q", name)
	return rt.Sup.Reload()
}

// Meta returns service identity and environment info for the web panel.
func (rt *Runtime) Meta() api.MetaInfo {
	return api.MetaInfo{
		Version:    version.Version,
		ConfigPath: rt.cfgPath,
		LogDir:     rt.settings.LogDir,
		APIAddr:    rt.settings.APIAddr,
		BootMode:   rt.bootMode,
	}
}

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
			// The stat+reload critical section shares editMu with the API's
			// config mutations: a ticker reload that raced an in-flight edit
			// could read the pre-edit file and commit a stale config right
			// over the edit's fresh one (a lost update that then persists,
			// because lastMod matches the new file until it changes again).
			rt.editMu.Lock()
			info, err := os.Stat(cfgPath)
			if err != nil {
				rt.editMu.Unlock()
				continue // file temporarily missing: keep the old config
			}
			if info.ModTime().Equal(lastMod) {
				rt.editMu.Unlock()
				continue
			}
			lastMod = info.ModTime()
			// Reload logs failures into supervisor.log itself and keeps
			// the previous config; nothing else to do here.
			_ = rt.Sup.Reload()
			rt.editMu.Unlock()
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
