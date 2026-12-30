package agent

import (
	"errors"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// agentsOfSystem is the service, if there is one.
func agentsOfSystem() []systemAgent {
	if !serviceExists(serviceName) {
		return nil
	}
	a := systemAgent{who: "the service " + serviceName, how: "in a PowerShell that was started with \"Run as administrator\""}
	if windows.GetCurrentProcessToken().IsElevated() {
		_, a.dir, _ = servicePaths()
		a.down = !serviceRuns(serviceName)
	}
	return []systemAgent{a}
}

func serviceRuns(name string) bool {
	m, err := mgr.Connect()
	if err != nil {
		return false
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(name)
	if err != nil {
		return false
	}
	defer func() { _ = s.Close() }()
	status, err := s.Query()
	return err == nil && status.State == svc.Running
}

// serviceExists needs no rights: a service that this user may not open is there.
func serviceExists(name string) bool {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseServiceHandle(m) }()
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	s, err := windows.OpenService(m, p, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	_ = windows.CloseServiceHandle(s)
	return true
}

// dirOfAgent is not known here: Windows has no signal that needs it.
func dirOfAgent(int) string { return "" }
