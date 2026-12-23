package plugin

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const testIdle = 20 * time.Millisecond

func call(t *testing.T, p *fakePool) {
	t.Helper()
	if err := p.do(context.Background(), func(*instance) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestPoolIdle_UnloadsAndLoadsAgain(t *testing.T) {
	p := newFakePool(4)
	p.unloadWhenIdle(testIdle)
	for i := range int32(3) {
		call(t, p)
		waitFor(t, func() bool { return p.closedCompiled.Load() == i+1 })
		if st := p.stats("x"); st.Instances != 0 {
			t.Errorf("unloaded, but %d instances are left", st.Instances)
		}
	}
	if n := p.made.Load(); n != 3 {
		t.Errorf("made %d instances; want one for each load", n)
	}
}

// The clock runs from the end of the last call, not from its start.
func TestPoolIdle_LongCallKeepsItLoaded(t *testing.T) {
	p := newFakePool(4)
	p.unloadWhenIdle(testIdle)
	long, err := p.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	call(t, p)
	time.Sleep(5 * testIdle)
	if n := p.closedCompiled.Load(); n != 0 {
		t.Fatalf("unloaded %d times under a running call", n)
	}
	p.release(long, false)
	waitFor(t, func() bool { return p.closedCompiled.Load() == 1 })
}

// A failed call leaves no instance, but the machine code.
func TestPoolIdle_UnloadsAfterAFailedCall(t *testing.T) {
	p := newFakePool(4)
	p.unloadWhenIdle(testIdle)
	_ = p.do(context.Background(), func(*instance) error { return errors.New("trap") })
	waitFor(t, func() bool { return p.closedCompiled.Load() == 1 })
}

func TestPoolIdle_OpenHandleKeepsItLoaded(t *testing.T) {
	p := newFakePool(4)
	p.unloadWhenIdle(testIdle)
	var pctx *pluginCtx
	_ = p.do(context.Background(), func(inst *instance) error {
		pctx = inst.pctx
		pctx.netHandles = map[uint32]*netHandle{1: {}}
		return nil
	})
	time.Sleep(5 * testIdle)
	if n := p.closedCompiled.Load(); n != 0 {
		t.Fatal("unloaded with a connection open")
	}
	pctx.netMu.Lock()
	delete(pctx.netHandles, 1)
	pctx.netMu.Unlock()
	waitFor(t, func() bool { return p.closedCompiled.Load() == 1 })
}

// max_instances: 1 is how a plugin keeps state in its memory.
func TestPoolIdle_PluginWithOneInstanceStays(t *testing.T) {
	for maxInstances, want := range map[uint32]bool{0: true, 1: false, 2: true} {
		l := &loaded{manifest: &pluginbundle.Manifest{Resources: pluginbundle.ManifestResources{MaxMemoryMB: 16, MaxInstances: maxInstances}}}
		opts := LoadOptions{}
		opts.fillDefaults()
		l.initRuntime(nil, opts)
		if got := l.pool.idleTimer != nil; got != want {
			t.Errorf("max_instances %d: unloads = %v; want %v", maxInstances, got, want)
		}
	}
}

// Calls that begin while the pool unloads never run on what is freed.
func TestPoolIdle_CallsRaceWithUnload(t *testing.T) {
	p := newFakePool(4)
	var inFlight, underCall atomic.Int32
	freed := p.onClose
	p.onClose = func(ctx context.Context) {
		if inFlight.Load() != 0 {
			underCall.Add(1)
		}
		freed(ctx)
	}
	p.unloadWhenIdle(time.Microsecond)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 500 {
				if err := p.do(context.Background(), func(*instance) error {
					inFlight.Add(1)
					defer inFlight.Add(-1)
					time.Sleep(time.Microsecond)
					return nil
				}); err != nil {
					t.Error(err)
				}
				time.Sleep(20 * time.Microsecond)
			}
		})
	}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				p.unload()
			}
		}
	}()
	wg.Wait()
	close(stop)
	if n := underCall.Load(); n != 0 {
		t.Errorf("unloaded %d times under a running call", n)
	}
	if p.closedCompiled.Load() == 0 {
		t.Error("never unloaded: the test shows nothing")
	}
	p.close(context.Background())
	if _, err := p.acquire(context.Background()); !errors.Is(err, errPoolClosed) {
		t.Errorf("acquire after close = %v", err)
	}
}

// Instances go first: the machine code stays for the next call.
func TestPoolIdle_FreesInstancesBeforeTheCode(t *testing.T) {
	p := newFakePool(4)
	p.unloadWhenIdle(time.Hour)
	p.instancesAfter = testIdle
	for i := range int32(2) {
		call(t, p)
		waitFor(t, func() bool { return p.stats("x").Instances == 0 })
		if n := p.made.Load(); n != i+1 {
			t.Errorf("made %d instances in %d calls", n, i+1)
		}
	}
	if n := p.closedCompiled.Load(); n != 0 {
		t.Errorf("the code was unloaded %d times", n)
	}
}
