//go:build !windows

package ending

import "errors"

func inService() bool { return false }

func deleteService() error { return errors.ErrUnsupported }

func deleteAtRestart(string, []string) (string, error) { return "", errors.ErrUnsupported }
