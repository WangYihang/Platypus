package ending

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func inService() bool {
	yes, err := svc.IsWindowsService()
	return err == nil && yes
}

// deleteService marks the service for deletion: it is gone once it ended.
func deleteService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if err := s.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return err
	}
	return nil
}

// deleteAtRestart lets Windows delete program, which runs, and those of dirs
// that are empty then, at its next start. The program gets another name first:
// one that is installed before that restart is not to be deleted.
func deleteAtRestart(program string, dirs []string) (string, error) {
	moved := fmt.Sprintf("%s.%d.old", program, os.Getpid())
	if err := os.Rename(program, moved); err != nil {
		return "", err
	}
	for _, p := range append([]string{moved}, dirs...) {
		name, err := windows.UTF16PtrFromString(p)
		if err == nil {
			err = windows.MoveFileEx(name, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		}
		if err != nil && p == moved {
			_ = os.Rename(moved, program)
			return "", fmt.Errorf("a program that runs cannot be deleted: %w", err)
		}
	}
	return moved, nil
}
