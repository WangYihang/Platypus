//go:build !linux

package usage

import "errors"

func readKernelLog() ([]logRecord, error) { return nil, errors.ErrUnsupported }

func bootID(string) string { return "" }
