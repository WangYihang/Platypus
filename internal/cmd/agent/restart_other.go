//go:build !unix && !windows

package agent

import "github.com/WangYihang/Platypus/pkg/options"

// restartFn: a process cannot replace itself off Unix, and nothing that
// the install command sets up would start the new one.
func restartFn(_ *options.Options, _ string) func() error { return nil }
