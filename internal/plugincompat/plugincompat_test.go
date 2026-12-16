package plugincompat_test

import (
	"errors"
	"io/fs"
	"path"
	"reflect"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	"github.com/WangYihang/Platypus/internal/server/sysplugins"
)

func TestParseImports_HandBuiltModule(t *testing.T) {
	wasm := wasmtest.Module(
		wasmtest.FuncImport{Module: "platypus", Name: "host_log",
			Params: []byte{wasmtest.I32, wasmtest.I64}, Results: []byte{wasmtest.I32}},
		wasmtest.FuncImport{Module: "platypus", Name: "host_fs_listdir_page",
			Params: []byte{wasmtest.I64}, Results: []byte{wasmtest.I64}},
		wasmtest.FuncImport{Module: "extism:host/env", Name: "alloc",
			Params: []byte{wasmtest.I64}, Results: []byte{wasmtest.I64}},
		wasmtest.FuncImport{Module: "wasi_snapshot_preview1", Name: "fd_write"},
	)
	got, err := plugincompat.ParseImports(wasm)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []plugincompat.Import{
		{Module: "platypus", Name: "host_log", Kind: plugincompat.ImportFunc},
		{Module: "platypus", Name: "host_fs_listdir_page", Kind: plugincompat.ImportFunc},
		{Module: "extism:host/env", Name: "alloc", Kind: plugincompat.ImportFunc},
		{Module: "wasi_snapshot_preview1", Name: "fd_write", Kind: plugincompat.ImportFunc},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("imports = %+v\nwant %+v", got, want)
	}
	req := plugincompat.RequirementsOf(got)
	if !reflect.DeepEqual(req.HostFunctions, []string{"host_fs_listdir_page", "host_log"}) ||
		!reflect.DeepEqual(req.Kernel, []string{"alloc"}) || len(req.Unresolvable) != 0 {
		t.Fatalf("requirements = %+v", req)
	}
}

func TestParseImports_NonFuncKinds(t *testing.T) {
	// Hand-encoded import section: a memory (min 1, max 2), a table
	// (funcref, min 0), a mutable i32 global and a memory64.
	body := []byte{
		0x04,
		0x03, 'e', 'n', 'v', 0x03, 'm', 'e', 'm', 0x02, 0x01, 0x01, 0x02,
		0x03, 'e', 'n', 'v', 0x03, 't', 'b', 'l', 0x01, 0x70, 0x00, 0x00,
		0x03, 'e', 'n', 'v', 0x01, 'g', 0x03, 0x7f, 0x01,
		0x03, 'e', 'n', 'v', 0x02, 'm', '6', 0x02, 0x04, 0x80, 0x01,
	}
	wasm := append([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
		0x00, 0x03, 0x01, 'x', 0x00, // custom section before imports
		0x02, byte(len(body))}, body...)
	got, err := plugincompat.ParseImports(wasm)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	kinds := []plugincompat.ImportKind{}
	for _, im := range got {
		kinds = append(kinds, im.Kind)
	}
	want := []plugincompat.ImportKind{plugincompat.ImportMemory, plugincompat.ImportTable,
		plugincompat.ImportGlobal, plugincompat.ImportMemory}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
}

func TestParseImports_Malformed(t *testing.T) {
	if _, err := plugincompat.ParseImports([]byte("not wasm at all")); !errors.Is(err, plugincompat.ErrNotWasm) {
		t.Fatalf("garbage: err = %v", err)
	}
	full := wasmtest.Module(wasmtest.Funcs("platypus", "host_log")...)
	// Header (8) + type section (6) end at 14, a valid import-less
	// module; any cut after that lands inside a section.
	for i := 15; i < len(full); i++ {
		if _, err := plugincompat.ParseImports(full[:i]); err == nil {
			t.Fatalf("truncated at %d/%d parsed without error", i, len(full))
		}
	}
	if got, err := plugincompat.ParseImports(wasmtest.Module()); err != nil || got != nil {
		t.Fatalf("empty module = %v, %v", got, err)
	}
}

// TestParseImports_StagedSystemPlugin reads a real plugin from the
// server's embedded system bundle.
func TestParseImports_StagedSystemPlugin(t *testing.T) {
	bundle := sysplugins.PrebuiltFS()
	wasmPath := ""
	_ = fs.WalkDir(bundle, "com.platypus.sys-info", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path.Ext(p) == ".wasm" {
			wasmPath = p
		}
		return nil
	})
	if wasmPath == "" {
		t.Fatal("sys-info not staged in the embedded bundle")
	}
	wasm, err := fs.ReadFile(bundle, wasmPath)
	if err != nil {
		t.Fatal(err)
	}
	imports, err := plugincompat.ParseImports(wasm)
	if err != nil {
		t.Fatalf("parse %s: %v", wasmPath, err)
	}
	req := plugincompat.RequirementsOf(imports)
	if len(req.HostFunctions) == 0 || len(req.Kernel) == 0 {
		t.Fatalf("%s: requirements = %+v; want platypus and kernel imports", wasmPath, req)
	}
	if len(req.Unresolvable) != 0 {
		t.Fatalf("%s: unresolvable imports %v", wasmPath, req.Unresolvable)
	}
	// Whatever the staged build imports, the verdict must agree with
	// a direct check against the legacy host-function list.
	legacy := map[string]bool{}
	for _, f := range plugincompat.LegacyHostFunctions {
		legacy[f] = true
	}
	wantOK := true
	for _, f := range req.HostFunctions {
		if !legacy[f] {
			wantOK = false
		}
	}
	v := plugincompat.Check(req, plugincompat.Resolve(nil))
	if v.OK() != wantOK {
		t.Fatalf("%s on a legacy agent: verdict %+v, want ok=%v", wasmPath, v, wantOK)
	}
}

// Every staged system plugin must parse; none may import from a module
// no agent provides.
func TestParseImports_WholeEmbeddedBundle(t *testing.T) {
	bundle := sysplugins.PrebuiltFS()
	n := 0
	err := fs.WalkDir(bundle, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".wasm" {
			return err
		}
		n++
		wasm, err := fs.ReadFile(bundle, p)
		if err != nil {
			return err
		}
		imports, err := plugincompat.ParseImports(wasm)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			return nil
		}
		if req := plugincompat.RequirementsOf(imports); len(req.Unresolvable) != 0 {
			t.Errorf("%s: unresolvable %v", p, req.Unresolvable)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no wasm in the embedded bundle")
	}
}

func TestResolve_LegacyDefault(t *testing.T) {
	s := plugincompat.Resolve(nil)
	if !s.Legacy {
		t.Fatal("nil advertisement must resolve as legacy")
	}
	if s.HostFunctions["host_fs_listdir_page"] {
		t.Fatal("legacy agents predate host_fs_listdir_page (#403)")
	}
	for _, f := range []string{"host_log", "host_fs_listdir", "host_fs_stat", "host_net_accept"} {
		if !s.HostFunctions[f] {
			t.Fatalf("legacy agents register %s", f)
		}
	}
	if s.HasFeature(plugincompat.FeatureContinuation) {
		t.Fatal("legacy agents have no features")
	}

	req := plugincompat.Requirements{HostFunctions: []string{"host_fs_listdir_page", "host_log"}}
	v := plugincompat.Check(req, s)
	if v.OK() || v.Reason() != "needs agent upgrade: missing host_fs_listdir_page" {
		t.Fatalf("verdict = %+v reason %q", v, v.Reason())
	}
	adv := &plugincompat.Advertisement{HostFunctions: append(plugincompat.LegacyHostFunctions, "host_fs_listdir_page")}
	if v := plugincompat.Check(req, plugincompat.Resolve(adv)); !v.OK() {
		t.Fatalf("advertising agent: %+v", v)
	}
}

func TestCheck_KernelAndUnknownModules(t *testing.T) {
	s := plugincompat.Resolve(nil)
	v := plugincompat.Check(plugincompat.Requirements{Kernel: []string{"alloc", "brand_new_kernel_fn"}}, s)
	if v.OK() || v.Missing[0] != "extism:host/env::brand_new_kernel_fn" ||
		!strings.HasPrefix(v.Reason(), plugincompat.NeedsUpgradePrefix) {
		t.Fatalf("kernel verdict = %+v", v)
	}
	req := plugincompat.RequirementsOf([]plugincompat.Import{
		{Module: "extism:host/user", Name: "my_fn"}, {Module: "wasi_snapshot_preview1", Name: "fd_write"},
	})
	v = plugincompat.Check(req, s)
	if v.OK() || !v.Unsupported || !strings.Contains(v.Reason(), "extism:host/user::my_fn") {
		t.Fatalf("unknown module verdict = %+v %q", v, v.Reason())
	}
}

func TestCheckFeature(t *testing.T) {
	v := plugincompat.CheckFeature(plugincompat.FeatureContinuation, plugincompat.Resolve(nil))
	if v.Reason() != "needs agent upgrade: missing feature plugin_continuation" {
		t.Fatalf("reason = %q", v.Reason())
	}
	adv := &plugincompat.Advertisement{Features: []string{plugincompat.FeatureContinuation}}
	if !plugincompat.CheckFeature(plugincompat.FeatureContinuation, plugincompat.Resolve(adv)).OK() {
		t.Fatal("advertised feature refused")
	}
}

func TestCache(t *testing.T) {
	c := plugincompat.NewCache()
	loads := 0
	load := func() ([]byte, []byte, error) {
		loads++
		return wasmtest.Module(wasmtest.Funcs("platypus", "host_fs_listdir_page")...), nil, nil
	}
	for i := 0; i < 3; i++ {
		r, err := c.ForVersion("system", "p", "1.0.0", load)
		if err != nil || len(r.HostFunctions) != 1 {
			t.Fatalf("r = %+v err %v", r, err)
		}
	}
	if loads != 1 {
		t.Fatalf("loads = %d; want 1 (cached per plugin id + version)", loads)
	}
	if _, err := c.ForVersion("system", "p", "1.0.1", load); err != nil || loads != 2 {
		t.Fatalf("new version must load: loads=%d err=%v", loads, err)
	}
	// Errors are not cached.
	if _, err := c.ForVersion("system", "bad", "1", func() ([]byte, []byte, error) { return []byte("x"), nil, nil }); err == nil {
		t.Fatal("garbage parsed")
	}
	// Same id+version, different bytes: distinct entries.
	a, _ := c.ForBytes("p", "1", wasmtest.Module(wasmtest.Funcs("platypus", "host_log")...), nil)
	b, _ := c.ForBytes("p", "1", wasmtest.Module(wasmtest.Funcs("platypus", "host_exec")...), nil)
	if a.HostFunctions[0] != "host_log" || b.HostFunctions[0] != "host_exec" {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
}

func TestManifestFeatures(t *testing.T) {
	got, err := plugincompat.ManifestFeatures([]byte("id: x\nrequires_features: [b, a, \"\", a]\n"))
	if err != nil || len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("got %v err %v", got, err)
	}
	if got, err := plugincompat.ManifestFeatures(nil); err != nil || got != nil {
		t.Fatalf("nil manifest: %v %v", got, err)
	}
	if _, err := plugincompat.ManifestFeatures([]byte(":\n\t- [")); err == nil {
		t.Fatal("garbage manifest parsed")
	}
}

func TestCheck_ManifestFeatures(t *testing.T) {
	c := plugincompat.NewCache()
	wasm := wasmtest.Module(wasmtest.Funcs("platypus", "host_log")...)
	manifest := []byte("requires_features: [" + plugincompat.FeatureTolerantTypedResponses + "]\n")
	req, err := c.ForBytes("p", "1", wasm, manifest)
	if err != nil {
		t.Fatal(err)
	}
	v := plugincompat.Check(req, plugincompat.Resolve(&plugincompat.Advertisement{HostFunctions: []string{"host_log"}}))
	if v.Reason() != "needs agent upgrade: missing feature "+plugincompat.FeatureTolerantTypedResponses {
		t.Fatalf("reason = %q", v.Reason())
	}
	ok := plugincompat.Check(req, plugincompat.Resolve(&plugincompat.Advertisement{
		HostFunctions: []string{"host_log"},
		Features:      []string{plugincompat.FeatureTolerantTypedResponses},
	}))
	if !ok.OK() {
		t.Fatalf("advertised feature refused: %+v", ok)
	}
	// An unparseable manifest declares nothing but keeps the import check.
	bad, err := c.ForBytes("p", "2", wasmtest.Module(wasmtest.Funcs("platypus", "host_fs_listdir_page")...), []byte("not: [yaml"))
	if err != nil || len(bad.HostFunctions) != 1 || len(bad.Features) != 0 {
		t.Fatalf("bad manifest: %+v err %v", bad, err)
	}
	// Same wasm, manifest without the requirement: a separate entry.
	plain, _ := c.ForBytes("p", "1", wasm, []byte("id: p\n"))
	if len(plain.Features) != 0 {
		t.Fatalf("plain = %+v", plain)
	}
}
