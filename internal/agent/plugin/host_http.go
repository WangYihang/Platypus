package plugin

import (
	"context"

	extism "github.com/extism/go-sdk"
)

// hostHTTP is not implemented: it always answers capability_denied, so that a
// plugin made for it still loads. It would need CapNetHTTP and the hosts of
// capabilities.net.http.hosts.
func (pctx *pluginCtx) hostHTTP(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	returnEnvelope(p, stack, denied("net.http (not implemented in MVP)"))
}
