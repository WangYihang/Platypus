//go:build !windows

package main

import (
	"errors"

	"github.com/WangYihang/Platypus/pkg/options"
)

func manageService(*options.Options) error {
	return errors.New("--service is for Windows; elsewhere, let the service manager of the system start the agent (docs/agent-link.md has a systemd unit)")
}

func runAsService(*options.Options) bool { return false }
