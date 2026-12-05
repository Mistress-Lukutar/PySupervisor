// File:    service.go
// Brief:   Windows service integration: handler, install, uninstall.
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.1

package winsvc

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"pysupervisor/internal/runtime"
)

// SCM identity of the supervisor service.
const (
	Name        = "PySupervisor"
	DisplayName = "PySupervisor Script Supervisor"
	Description = "Keeps user scripts (Python/bat) running: auto-restart, " +
		"crash-loop cooldown and hot config reload. Managed by PySupervisor."
)

// App implements svc.Handler on top of the shared runtime boot sequence.
type App struct {
	CfgPath string
}

// Execute runs the supervision core inside the SCM contract.
func (a *App) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 15000}

	rt, err := runtime.Boot(a.CfgPath, runtime.BootModeService)
	if err != nil {
		// The service exits with a non-zero code; SCM recovery actions
		// configured by Install restart it automatically.
		return false, 1
	}
	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending, WaitHint: 15000}
			rt.Shutdown()
			return false, 0
		}
	}
	return false, 0
}

// Run blocks serving the service control manager. Called by main when the
// process is started by the SCM (auto-detect via svc.IsWindowsService).
func Run(cfgPath string) error {
	return svc.Run(Name, &App{CfgPath: cfgPath})
}

// Install registers the service with delayed auto-start and SCM recovery
// actions (restart the whole supervisor if its process dies).
func Install(exePath string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager (run elevated): %w", err)
	}
	defer m.Disconnect()

	s, err := m.CreateService(Name, exePath, mgr.Config{
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
		DisplayName:      DisplayName,
		Description:      Description,
	})
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer s.Close()

	// Second line of defense: if the supervisor process itself dies,
	// SCM restarts it; the single-instance mutex prevents duplicates.
	actions := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}
	if err := s.SetRecoveryActions(actions, 86400); err != nil {
		return fmt.Errorf("set recovery actions: %w", err)
	}
	return nil
}

// StartService starts the installed service.
func StartService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("service %s is not installed: %w", Name, err)
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		return fmt.Errorf("start service: %w", err)
	}
	return nil
}

// Uninstall stops (if running) and deletes the service.
func Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager (run elevated): %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("service %s is not installed: %w", Name, err)
	}
	defer s.Close()

	status, err := s.Query()
	if err == nil && status.State != svc.Stopped {
		_, err = s.Control(svc.Stop)
		if err != nil {
			return fmt.Errorf("stop service: %w", err)
		}
		// Wait up to 15 seconds for a graceful stop.
		deadline := time.Now().Add(15 * time.Second)
		for {
			status, err = s.Query()
			if err != nil || status.State == svc.Stopped {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("service %s did not stop within 15s", Name)
			}
			time.Sleep(300 * time.Millisecond)
		}
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("delete service: %w", err)
	}
	return nil
}
