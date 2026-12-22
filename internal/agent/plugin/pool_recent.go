package plugin

import (
	"slices"
	"sync"
)

// maxLoaded is how many plugins stay loaded without a call in flight. One
// takes about 5 MB, and a collection of everything uses 17 one after the
// other. More than the pages need that people have open together.
const maxLoaded = 8

// recentPools are a registry's pools that were used last, the latest
// first. Those that fall out at the end are unloaded.
type recentPools struct {
	mu    sync.Mutex
	pools []*instancePool
}

func (r *recentPools) use(p *instancePool) {
	if r == nil || p.idleTimer == nil {
		return
	}
	r.mu.Lock()
	r.pools = slices.DeleteFunc(r.pools, func(o *instancePool) bool { return o == p })
	r.pools = slices.Insert(r.pools, 0, p)
	var old []*instancePool
	if len(r.pools) > maxLoaded {
		old = slices.Clone(r.pools[maxLoaded:])
		r.pools = slices.Delete(r.pools, maxLoaded, len(r.pools))
	}
	r.mu.Unlock()
	for _, o := range old {
		// One with a call in flight stays, and its own clock unloads it.
		o.unload()
	}
}
