package plugin

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	extism "github.com/extism/go-sdk"
)

// fakePool builds a pool whose instances carry no wasm (plugin nil),
// counting how many were made and closed.
type fakePool struct {
	*instancePool
	made, closedCompiled atomic.Int32
}

func newFakePool(size int) *fakePool {
	f := &fakePool{}
	f.instancePool = newInstancePool(size, func(context.Context) (*instance, error) {
		f.made.Add(1)
		return &instance{pctx: &pluginCtx{}}, nil
	}, func(context.Context) { f.closedCompiled.Add(1) })
	return f
}

func TestPoolSize_DefaultCapAndMemoryBudget(t *testing.T) {
	cases := []struct {
		mb, maxInst uint32
		want        int
	}{
		{16, 0, defaultMaxInstances},
		{64, 0, defaultMaxInstances},
		{128, 0, 4},
		{256, 0, 2},
		{1024, 0, 1}, // over the budget alone: still one instance
		{16, 1, 1},
		{16, 16, 16},
		{64, 16, poolMemoryBudgetMB / 64},
	}
	for _, c := range cases {
		m := &Manifest{Resources: ManifestResources{MaxMemoryMB: c.mb, MaxInstances: c.maxInst}}
		got := poolSize(m)
		if got != c.want {
			t.Errorf("poolSize(mem=%d, max_instances=%d) = %d; want %d", c.mb, c.maxInst, got, c.want)
		}
		if got > 1 && got*int(c.mb) > poolMemoryBudgetMB {
			t.Errorf("poolSize(mem=%d) = %d exceeds the %d MB budget", c.mb, got, poolMemoryBudgetMB)
		}
	}
}

// Terminals and transfers last for hours or days. However many there are,
// a call finds an instance.
func TestPool_StreamsLeaveOneForCalls(t *testing.T) {
	m := &Manifest{Resources: ManifestResources{MaxMemoryMB: 16}, Streams: []ManifestStream{{}}}
	if n := poolSize(m); n != MaxManifestInstances {
		t.Errorf("poolSize with streams = %d; want %d", n, MaxManifestInstances)
	}
	p := newFakePool(3)
	var streams []*instance
	for range 2 {
		inst, err := p.acquireStream(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		streams = append(streams, inst)
	}
	short, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.acquireStream(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("third stream = %v; want it to wait", err)
	}
	if err := p.do(t.Context(), func(*instance) error { return nil }); err != nil {
		t.Errorf("a call beside the streams: %v", err)
	}
	p.release(streams[0], false)
	if err := p.doStream(t.Context(), func(*instance) error { return nil }); err != nil {
		t.Errorf("a stream after one ended: %v", err)
	}
	// One instance serves both.
	if err := newFakePool(1).doStream(t.Context(), func(*instance) error { return nil }); err != nil {
		t.Error(err)
	}
}

func TestManifestValidate_MaxInstancesCeiling(t *testing.T) {
	r := ManifestResources{MaxMemoryMB: 16, MaxInvocationMS: 1000, MaxInstances: MaxManifestInstances + 1}
	if errs := r.validate(); len(errs) != 1 {
		t.Errorf("validate() = %v; want the max_instances error", errs)
	}
	r.MaxInstances = 1
	if errs := r.validate(); len(errs) != 0 {
		t.Errorf("validate() = %v; want none", errs)
	}
}

// Instances are made lazily and reused: sequential calls share one.
func TestPool_LazyAndReused(t *testing.T) {
	p := newFakePool(4)
	for range 5 {
		if err := p.do(context.Background(), func(*instance) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if n := p.made.Load(); n != 1 {
		t.Errorf("made %d instances for sequential calls; want 1", n)
	}
	if st := p.stats("x"); st.Instances != 1 || st.InUse != 0 || st.WaitCount != 5 {
		t.Errorf("stats = %+v; want 1 instance, 0 in use, 5 acquires", st)
	}
}

// A call that fails discards its instance; the next call gets a fresh
// one instead of the failed instance's state.
func TestPool_FailedInstanceDiscarded(t *testing.T) {
	p := newFakePool(4)
	var trapped *instance
	err := p.do(context.Background(), func(inst *instance) error {
		trapped = inst
		return errors.New("wasm error: unreachable")
	})
	if err == nil {
		t.Fatal("do returned nil for a failed call")
	}
	if st := p.stats("x"); st.Instances != 0 {
		t.Errorf("failed instance kept: %+v", st)
	}
	_ = p.do(context.Background(), func(inst *instance) error {
		if inst == trapped {
			t.Error("trapped instance was handed out again")
		}
		return nil
	})
	if n := p.made.Load(); n != 2 {
		t.Errorf("made %d instances; want 2 (the failed one replaced)", n)
	}
}

// The pool never runs more than its cap at once, and never holds more
// instances than that: memory stays bounded by cap × max_memory_mb.
func TestPool_BoundedUnderLoad(t *testing.T) {
	const size = 3
	p := newFakePool(size)
	var cur, peak atomic.Int32
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = p.do(context.Background(), func(*instance) error {
				n := cur.Add(1)
				for {
					old := peak.Load()
					if n <= old || peak.CompareAndSwap(old, n) {
						break
					}
				}
				time.Sleep(time.Millisecond)
				cur.Add(-1)
				return nil
			})
		}()
	}
	wg.Wait()
	if peak.Load() > size {
		t.Errorf("peak concurrency %d > cap %d", peak.Load(), size)
	}
	if n := p.made.Load(); n > size {
		t.Errorf("made %d instances > cap %d", n, size)
	}
	if st := p.stats("x"); st.Instances > size || st.InUse != 0 || st.WaitCount != 64 {
		t.Errorf("stats = %+v", st)
	}
}

// max_instances = 1: a second call waits for the first, and gives up
// when its context ends first.
func TestPool_SingleInstanceSerialises(t *testing.T) {
	p := newFakePool(1)
	inst, err := p.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second acquire = %v; want it to wait and time out", err)
	}
	got := make(chan *instance)
	go func() {
		i, _ := p.acquire(context.Background())
		got <- i
	}()
	select {
	case <-got:
		t.Fatal("second acquire returned while the only instance was busy")
	case <-time.After(50 * time.Millisecond):
	}
	p.release(inst, false)
	select {
	case i := <-got:
		if i != inst {
			t.Error("waiter did not get the released instance")
		}
		p.release(i, false)
	case <-time.After(5 * time.Second):
		t.Fatal("waiter never got the instance")
	}
	if st := p.stats("x"); st.WaitBuckets[len(st.WaitBuckets)-1] != st.WaitCount {
		t.Errorf("cumulative wait buckets %v do not end at count %d", st.WaitBuckets, st.WaitCount)
	}
}

// close shuts idle instances at once, waits for busy ones, closes them
// on release, then frees the compiled module; acquires fail after.
func TestPool_CloseDrainsAll(t *testing.T) {
	p := newFakePool(4)
	busy, _ := p.acquire(context.Background())
	idle, _ := p.acquire(context.Background())
	p.release(idle, false)
	if st := p.stats("x"); st.Instances != 2 || st.InUse != 1 {
		t.Fatalf("stats = %+v", st)
	}

	closed := make(chan struct{})
	go func() {
		p.close(context.Background())
		close(closed)
	}()
	waitFor(t, func() bool { return p.stats("x").Instances == 1 }) // idle one gone
	select {
	case <-closed:
		t.Fatal("close returned while an instance was busy")
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := p.acquire(context.Background()); !errors.Is(err, errPoolClosed) {
		t.Errorf("acquire on a closing pool = %v; want errPoolClosed", err)
	}
	p.release(busy, false)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("close did not return after the busy instance was released")
	}
	if st := p.stats("x"); st.Instances != 0 || st.InUse != 0 {
		t.Errorf("stats after close = %+v; want none", st)
	}
	if p.closedCompiled.Load() != 1 {
		t.Errorf("compiled module closed %d times; want 1", p.closedCompiled.Load())
	}
	p.close(context.Background()) // idempotent
}

// A close whose context ends stops waiting: busy instances have their
// handles reaped and the compiled module is closed under them.
func TestPool_CloseGivesUpOnContext(t *testing.T) {
	p := newFakePool(2)
	busy, _ := p.acquire(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	p.close(ctx)
	if p.closedCompiled.Load() != 1 {
		t.Error("compiled module not closed after the drain timeout")
	}
	p.release(busy, false)
	if st := p.stats("x"); st.Instances != 0 {
		t.Errorf("busy instance kept after release on a closed pool: %+v", st)
	}
}

// Every acquire / release / close interleaving is race-free.
func TestPool_ConcurrentWithClose(t *testing.T) {
	p := newFakePool(4)
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_ = p.do(context.Background(), func(*instance) error { return nil })
			}
		}()
	}
	time.Sleep(5 * time.Millisecond)
	p.close(context.Background())
	wg.Wait()
	if st := p.stats("x"); st.Instances != 0 || st.InUse != 0 {
		t.Errorf("stats after close = %+v", st)
	}
}

// Host functions are bound once, at compile time, to the plugin-wide
// pluginCtx; route sends each call to the calling instance's copy.
func TestRoute_UsesCallingInstanceState(t *testing.T) {
	base := &pluginCtx{id: "p"}
	a, b := base.forInstance(), base.forInstance()
	a.setCorrelationID("corr-a")
	b.setCorrelationID("corr-b")
	var seen []string
	fn := base.route(func(pctx *pluginCtx, _ context.Context, _ *extism.CurrentPlugin, _ []uint64) {
		seen = append(seen, pctx.correlationID())
	}, nil, nil)
	fn(context.WithValue(context.Background(), instanceCtxKey{}, a), nil, nil)
	fn(context.WithValue(context.Background(), instanceCtxKey{}, b), nil, nil)
	fn(context.Background(), nil, nil)
	if len(seen) != 3 || seen[0] != "corr-a" || seen[1] != "corr-b" || seen[2] != "" {
		t.Errorf("route saw %q; want [corr-a corr-b \"\"]", seen)
	}
	if a.id != "p" {
		t.Errorf("forInstance lost the plugin id: %q", a.id)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
