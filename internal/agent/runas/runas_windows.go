package runas

import (
	"context"
	"errors"
	"os/exec"
)

// Supported says whether the agent can become a user on this system.
const Supported = false

var errUnsupported = refuse(CodeCannotSwitch, "the agent cannot become another user on Windows")

// Lookup always fails on Windows.
func Lookup(context.Context, string) (*User, error) { return nil, errUnsupported }

// Prepare always fails on Windows.
func (*User) Prepare(*exec.Cmd, map[string]string) error { return errors.New(errUnsupported.Message) }

// PrepareToBecome always fails on Windows.
func (*User) PrepareToBecome(*exec.Cmd) ([]string, error) {
	return nil, errors.New(errUnsupported.Message)
}
