package plugin

import (
	"context"
	"testing"
	"time"

	extism "github.com/extism/go-sdk"
)

// poolOfEmptyPlugins makes real instances, of a module without anything.
func poolOfEmptyPlugins(t *testing.T) *instancePool {
	t.Helper()
	ctx := context.Background()
	module := []byte("\x00asm\x01\x00\x00\x00")
	compiled, err := extism.NewCompiledPlugin(ctx, extism.Manifest{Wasm: []extism.Wasm{extism.WasmData{Data: module}}}, extism.PluginConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = compiled.Close(ctx) })
	return newInstancePool(1, func(ctx context.Context) (*instance, error) {
		p, err := compiled.Instance(ctx, extism.PluginInstanceConfig{})
		return &instance{plugin: p, pctx: &pluginCtx{}}, err
	}, nil)
}

func TestPool_ReplacesWornInstances(t *testing.T) {
	for _, tc := range []struct {
		name    string
		grow    bool
		prepare func(*instancePool, *instance)
		want    int
	}{
		{"fresh", false, nil, 1},
		{"grown", true, nil, 0},
		{"grown, with a connection open", true, func(_ *instancePool, i *instance) {
			i.pctx.netHandles = map[uint32]*netHandle{1: {}}
		}, 1},
		{"grown, keeps its state in memory", true, func(p *instancePool, _ *instance) {
			p.idleTimer = nil // as with max_instances: 1
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := poolOfEmptyPlugins(t)
			p.unloadWhenIdle(time.Hour)
			err := p.do(context.Background(), func(i *instance) error {
				if tc.grow {
					if _, ok := i.plugin.Memory().Grow(maxKernelBytes >> 16); !ok {
						t.Error("the memory did not grow")
					}
				}
				if tc.prepare != nil {
					tc.prepare(p, i)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := p.stats("x").Instances; got != tc.want {
				t.Errorf("%d instances are left; want %d", got, tc.want)
			}
		})
	}
}
