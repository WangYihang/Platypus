package agent

import (
	"errors"

	"golang.org/x/sys/windows"
)

// agentOfSystem says that the service is there and what to do, "" if it is not
// or this process has administrator rights.
func agentOfSystem() (who, how string) {
	if windows.GetCurrentProcessToken().IsElevated() || !serviceExists(serviceName) {
		return "", ""
	}
	return "the service " + serviceName, "Run a new install command in a PowerShell that was started with \"Run as administrator\""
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
