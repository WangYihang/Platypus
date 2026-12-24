//go:build !linux

package plugin

import (
	"context"
	"errors"
	"os/exec"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

func safeCommand(context.Context, pluginbundle.FixedCommand) (*exec.Cmd, func(), error) {
	return nil, nil, errors.New("fixed commands work on Linux only")
}
