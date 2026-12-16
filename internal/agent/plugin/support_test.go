package plugin

import (
	"context"
	"strings"
	"testing"

	extism "github.com/extism/go-sdk"
	"github.com/tetratelabs/wazero/api"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
)

func valueTypes(ts []api.ValueType) []byte {
	// api.ValueType is an alias of byte.
	return append([]byte(nil), ts...)
}

func loadModule(t *testing.T, wasm []byte) error {
	t.Helper()
	ctx := context.Background()
	p, err := extism.NewPlugin(ctx, extism.Manifest{Wasm: []extism.Wasm{extism.WasmData{Data: wasm}}},
		extism.PluginConfig{EnableWasi: true}, (&pluginCtx{}).buildHostFunctions())
	if err == nil {
		_ = p.Close(ctx)
	}
	return err
}

// The advertisement is read off the registration table, so a module
// importing every advertised name with its registered signature loads.
func TestHostFunctionNames_MatchRegistrationTable(t *testing.T) {
	names := HostFunctionNames()
	if len(names) == 0 {
		t.Fatal("no host functions")
	}
	var imports []wasmtest.FuncImport
	for _, f := range (&pluginCtx{}).buildHostFunctions() {
		imports = append(imports, wasmtest.FuncImport{
			Module: f.Namespace, Name: f.Name,
			Params: valueTypes(f.Params), Results: valueTypes(f.Returns),
		})
	}
	if len(imports) != len(names) {
		t.Fatalf("%d registered, %d advertised", len(imports), len(names))
	}
	if err := loadModule(t, wasmtest.Module(imports...)); err != nil {
		t.Fatalf("module importing every advertised host function: %v", err)
	}
	// And the check has teeth: an unregistered name does not load.
	bogus := wasmtest.Module(wasmtest.FuncImport{Module: plugincompat.ModulePlatypus, Name: "host_not_registered",
		Params: []byte{wasmtest.I64}, Results: []byte{wasmtest.I64}})
	if err := loadModule(t, bogus); err == nil {
		t.Fatal("module importing an unregistered host function loaded")
	}
}

// The legacy list is a frozen snapshot of the table before #403; it
// must stay a subset of what agents register, without the paging call.
func TestLegacyHostFunctions_SubsetOfRegistered(t *testing.T) {
	have := map[string]bool{}
	for _, n := range HostFunctionNames() {
		have[n] = true
	}
	for _, n := range plugincompat.LegacyHostFunctions {
		if !have[n] {
			t.Errorf("legacy host function %s is not registered any more", n)
		}
	}
	for _, n := range plugincompat.LegacyHostFunctions {
		if n == "host_fs_listdir_page" {
			t.Fatal("host_fs_listdir_page was added by #403; legacy agents lack it")
		}
	}
	if !have["host_fs_listdir_page"] {
		t.Fatal("this agent registers host_fs_listdir_page")
	}
}

// Every name the server assumes the extism kernel provides resolves in
// the go-sdk this agent links. Signatures are not known here, so a
// type mismatch counts as "present"; only a missing export fails.
func TestExtismKernelFunctions_Resolve(t *testing.T) {
	for _, name := range plugincompat.ExtismKernelFunctions {
		err := loadModule(t, wasmtest.Module(wasmtest.FuncImport{Module: plugincompat.ModuleExtismKernel, Name: name}))
		if err != nil && strings.Contains(err.Error(), "not exported") {
			t.Errorf("kernel function %s: %v", name, err)
		}
	}
	err := loadModule(t, wasmtest.Module(wasmtest.FuncImport{Module: plugincompat.ModuleExtismKernel, Name: "no_such_kernel_fn"}))
	if err == nil || !strings.Contains(err.Error(), "not exported") {
		t.Fatalf("missing kernel function: err = %v; the probe above relies on this wording", err)
	}
}

func TestAdvertisement(t *testing.T) {
	a := Advertisement()
	s := plugincompat.Resolve(&a)
	if s.Legacy || !s.HostFunctions["host_fs_listdir_page"] || !s.HasFeature(plugincompat.FeatureContinuation) ||
		!s.HasFeature(plugincompat.FeatureListdirStream) || !s.HasFeature(plugincompat.FeatureListdirSnapshot) {
		t.Fatalf("advertisement = %+v", a)
	}
	p := AdvertisementProto()
	if len(p.GetHostFunctions()) != len(a.HostFunctions) || len(p.GetFeatures()) != len(a.Features) {
		t.Fatalf("proto = %+v", p)
	}
}
