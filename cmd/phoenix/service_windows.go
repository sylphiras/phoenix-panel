//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

// serviceName is the name of the Windows service (sc.exe query Phoenix).
const serviceName = "Phoenix"

func init() {
	commands = append(commands,
		command{"service:install", "register Phoenix as a Windows service that starts with Windows", serviceInstall},
		command{"service:uninstall", "stop and remove the Windows service", serviceUninstall},
		command{"service:start", "start the Windows service", serviceStart},
		command{"service:stop", "stop the Windows service", serviceStop},
		command{"service:status", "show whether the Windows service is running", serviceStatus},
	)
}

func isWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// runAsService hands the process to the service manager. run gets a context
// that is cancelled when Windows asks the service to stop.
func runAsService(run func(ctx context.Context) error) error {
	return svc.Run(serviceName, &serviceHandler{run: run})
}

type serviceHandler struct {
	run func(ctx context.Context) error
}

func (h *serviceHandler) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	finish := func(err error) (bool, uint32) {
		if err != nil {
			if el, e := eventlog.Open(serviceName); e == nil {
				_ = el.Error(1, "Phoenix stopped: "+err.Error())
				el.Close()
			}
			// A service-specific exit code makes Windows apply the
			// recovery actions (restart after a few seconds).
			return true, 1
		}
		return false, 0
	}
	for {
		select {
		case err := <-done:
			return finish(err)
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: 20000}
				cancel()
				select {
				case <-done:
				case <-time.After(20 * time.Second):
				}
				return false, 0
			}
		}
	}
}

func serviceInstall(_ context.Context, g *globals, args []string) error {
	fs := newFlags("service:install")
	logFile := fs.String("log", "", `log file (default: logs\phoenix.log next to the .env file)`)
	account := fs.String("account", "LocalSystem", `account the service runs as, e.g. "NT AUTHORITY\LocalService"`)
	depends := fs.String("depends", "", "comma-separated services to start first, e.g. MariaDB")
	start := fs.Bool("start", true, "start the service after installing it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return err
	}
	// The service starts in C:\Windows\System32, so every path is absolute.
	env, err := filepath.Abs(g.envFile)
	if err != nil {
		return err
	}
	if _, err := os.Stat(env); err != nil {
		return fmt.Errorf("%s: %w (create it with environment:setup first, or pass -env)", env, err)
	}
	lf := *logFile
	if lf == "" {
		lf = filepath.Join(filepath.Dir(env), "logs", "phoenix.log")
	}
	if lf, err = filepath.Abs(lf); err != nil {
		return err
	}
	svcArgs := []string{"-env", env, "-log", lf}
	if g.debug {
		svcArgs = append(svcArgs, "-debug")
	}
	svcArgs = append(svcArgs, "serve")

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connecting to the service manager (run this as Administrator): %w", err)
	}
	defer m.Disconnect()

	conf := mgr.Config{
		DisplayName: "Phoenix panel",
		Description: "Phoenix game server panel (web interface and API for Wings nodes).",
		StartType:   mgr.StartAutomatic,
		// Delayed start gives a local database time to come up.
		DelayedAutoStart: true,
		ServiceStartName: *account,
	}
	if *account == "LocalSystem" {
		conf.ServiceStartName = ""
	}
	for _, d := range strings.Split(*depends, ",") {
		if d = strings.TrimSpace(d); d != "" {
			conf.Dependencies = append(conf.Dependencies, d)
		}
	}

	s, err := m.OpenService(serviceName)
	if err == nil {
		// Already installed: update it in place (used by the updater).
		defer s.Close()
		cur, err := s.Config()
		if err != nil {
			return err
		}
		cur.BinaryPathName = windows.EscapeArg(exe) + " " + joinArgs(svcArgs)
		cur.DisplayName, cur.Description = conf.DisplayName, conf.Description
		cur.StartType, cur.DelayedAutoStart = conf.StartType, conf.DelayedAutoStart
		cur.ServiceStartName, cur.Dependencies = conf.ServiceStartName, conf.Dependencies
		if cur.ServiceStartName == "" {
			cur.ServiceStartName = "LocalSystem"
		}
		if err := s.UpdateConfig(cur); err != nil {
			return fmt.Errorf("updating the service: %w", err)
		}
		fmt.Println("Updated the Phoenix service.")
	} else {
		s, err = m.CreateService(serviceName, exe, conf, svcArgs...)
		if err != nil {
			return fmt.Errorf("creating the service: %w", err)
		}
		defer s.Close()
		fmt.Println("Installed the Phoenix service.")
	}
	restart := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 5 * time.Second}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{restart, restart, restart}, 24*60*60); err != nil {
		return fmt.Errorf("setting the restart policy: %w", err)
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return fmt.Errorf("setting the restart policy: %w", err)
	}
	// Errors that happen before the log file opens go to the Event Log.
	if err := eventlog.InstallAsEventCreate(serviceName, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil && !strings.Contains(err.Error(), "exists") {
		fmt.Fprintln(os.Stderr, "warning: could not register the Event Log source:", err)
	}
	fmt.Println(" Config:", env)
	fmt.Println(" Log:   ", lf)
	if *start {
		return startService(s)
	}
	return nil
}

func joinArgs(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = windows.EscapeArg(a)
	}
	return strings.Join(q, " ")
}

func serviceUninstall(_ context.Context, _ *globals, args []string) error {
	if err := newFlags("service:uninstall").Parse(args); err != nil {
		return err
	}
	m, s, err := openService()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	_ = stopService(s)
	if err := s.Delete(); err != nil {
		return fmt.Errorf("removing the service: %w", err)
	}
	_ = eventlog.Remove(serviceName)
	fmt.Println("Removed the Phoenix service. The configuration, logs and database were kept.")
	return nil
}

func serviceStart(_ context.Context, _ *globals, args []string) error {
	if err := newFlags("service:start").Parse(args); err != nil {
		return err
	}
	m, s, err := openService()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	return startService(s)
}

func serviceStop(_ context.Context, _ *globals, args []string) error {
	if err := newFlags("service:stop").Parse(args); err != nil {
		return err
	}
	m, s, err := openService()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	if err := stopService(s); err != nil {
		return err
	}
	fmt.Println("Stopped the Phoenix service.")
	return nil
}

func serviceStatus(_ context.Context, _ *globals, args []string) error {
	if err := newFlags("service:status").Parse(args); err != nil {
		return err
	}
	m, s, err := openService()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return err
	}
	fmt.Println("Phoenix service:", stateName(st.State))
	return nil
}

func openService() (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, fmt.Errorf("connecting to the service manager (run this as Administrator): %w", err)
	}
	s, err := m.OpenService(serviceName)
	if err != nil {
		m.Disconnect()
		return nil, nil, fmt.Errorf("the Phoenix service is not installed (run service:install): %w", err)
	}
	return m, s, nil
}

func startService(s *mgr.Service) error {
	if st, err := s.Query(); err == nil && st.State == svc.Running {
		fmt.Println("The Phoenix service is already running.")
		return nil
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("starting the service: %w", err)
	}
	for range 30 {
		st, err := s.Query()
		if err != nil {
			return err
		}
		switch st.State {
		case svc.Running:
			fmt.Println("Started the Phoenix service.")
			return nil
		case svc.Stopped:
			return errors.New("the service stopped right after starting; check the log file and the Windows Event Log")
		}
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Println("The Phoenix service is starting.")
	return nil
}

func stopService(s *mgr.Service) error {
	st, err := s.Control(svc.Stop)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return nil
		}
		return fmt.Errorf("stopping the service: %w", err)
	}
	for i := 0; st.State != svc.Stopped && i < 60; i++ {
		time.Sleep(500 * time.Millisecond)
		if st, err = s.Query(); err != nil {
			return err
		}
	}
	if st.State != svc.Stopped {
		return errors.New("the service did not stop within 30 seconds")
	}
	return nil
}

func stateName(s svc.State) string {
	switch s {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "starting"
	case svc.StopPending:
		return "stopping"
	case svc.Running:
		return "running"
	case svc.ContinuePending, svc.PausePending, svc.Paused:
		return "paused"
	}
	return fmt.Sprintf("unknown (%d)", s)
}
