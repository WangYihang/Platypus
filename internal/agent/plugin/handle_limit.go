package plugin

import "fmt"

// maxOpenHandles is how many processes, and how many connections and
// listeners, one instance may have open at a time. While it has any it is
// neither unloaded nor replaced (pool_idle.go, pool_worn.go), so they must
// not pile up from call to call.
const maxOpenHandles = 128

func (pctx *pluginCtx) netHandlesFull() *envelope {
	pctx.netMu.Lock()
	defer pctx.netMu.Unlock()
	return tooManyOpen(len(pctx.netHandles), "connections")
}

func (pctx *pluginCtx) processHandlesFull() *envelope {
	pctx.processMu.Lock()
	defer pctx.processMu.Unlock()
	return tooManyOpen(len(pctx.processHandles), "processes")
}

func tooManyOpen(open int, what string) *envelope {
	if open < maxOpenHandles {
		return nil
	}
	e := failed(fmt.Sprintf("too_many_open_handles: %d %s are open, close some first", open, what))
	return &e
}
