package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// host_home_dir returns {"home": "/home/alice"}, the home directory of the
// user that runs the agent, which the sandbox cannot know. It needs
// CapSysInfo. An error begins with "home_dir:".
//
// os.UserHomeDir comes first, then os/user.Current where the variable is
// missing.
type homeDirJSON struct {
	Home string `json:"home"`
}

// pluginHomeDir resolves the agent user's home directory. Shared by
// host_home_dir and the fs.write `~/` allowlist expansion so both
// always agree on the target directory.
func pluginHomeDir() (string, error) {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Clean(home), nil
	}
	current, err := user.Current()
	if err != nil {
		return "", err
	}
	if current.HomeDir == "" {
		return "", errors.New("user has no home directory")
	}
	return filepath.Clean(current.HomeDir), nil
}

func (pctx *pluginCtx) hostHomeDir(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapSysInfo] {
		returnEnvelope(p, stack, denied("sysinfo"))
		return
	}
	home, err := pluginHomeDir()
	if err != nil {
		returnEnvelope(p, stack, failed("home_dir: "+err.Error()))
		return
	}
	body, _ := json.Marshal(homeDirJSON{Home: home})
	returnEnvelope(p, stack, envelope{Ok: true, Data: body})
}
