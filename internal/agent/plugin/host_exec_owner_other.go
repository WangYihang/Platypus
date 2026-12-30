//go:build windows

package plugin

import "os/exec"

// brewOwnerAdjust never applies on Windows: there is no Homebrew there.
func (pctx *pluginCtx) brewOwnerAdjust(*exec.Cmd, string) (handled, refuse bool) {
	return false, false
}
