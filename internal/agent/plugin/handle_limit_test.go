package plugin

import (
	"strings"
	"testing"
)

func TestHandleLimit(t *testing.T) {
	pctx := &pluginCtx{netHandles: map[uint32]*netHandle{}, processHandles: map[uint32]*processHandle{}}
	for i := range uint32(maxOpenHandles) {
		if pctx.netHandlesFull() != nil || pctx.processHandlesFull() != nil {
			t.Fatalf("refused with %d open", i)
		}
		pctx.netHandles[i], pctx.processHandles[i] = &netHandle{}, &processHandle{}
	}
	for _, refusal := range []*envelope{pctx.netHandlesFull(), pctx.processHandlesFull()} {
		if refusal == nil || refusal.Ok || !strings.HasPrefix(refusal.Error, "too_many_open_handles") {
			t.Errorf("at the limit: %+v", refusal)
		}
	}
	delete(pctx.netHandles, 0)
	if pctx.netHandlesFull() != nil {
		t.Error("refused after one was closed")
	}
}
