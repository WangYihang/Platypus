package plugin

import (
	"context"
	"encoding/json"
	"runtime"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// host_uname returns what a plugin cannot know, as its own GOOS and GOARCH are
// those of wasm. It needs CapSysInfo:
//
//	{"os": "linux", "arch": "amd64", "go_version": "go1.25.9"}
//
// Anything more a plugin reads itself, from /proc/version and the like.

type unameJSON struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	GoVersion string `json:"go_version"`
}

func (pctx *pluginCtx) hostUname(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapSysInfo] {
		returnEnvelope(p, stack, denied("sysinfo"))
		return
	}
	body, _ := json.Marshal(unameJSON{
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		GoVersion: runtime.Version(),
	})
	returnEnvelope(p, stack, envelope{Ok: true, Data: body})
}
