package plugin

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// The agent reports the installed manifest's declared scopes in List
// (#475), so the server can diff an upgrade against them.
func TestList_ReportsDeclaredScopes(t *testing.T) {
	sk, pk, _ := GenerateKeyPair()
	manifest := strings.Replace(installManifestFor("com.example.scopes", "1.0.0", HumanKeyID(pk)),
		"resources:", "capabilities:\n  kv: true\n  fs.read: { paths: [/etc, /var/log] }\n  exec: { commands: [/usr/bin/id] }\nresources:", 1)
	reg, err := New(Options{Paths: NewPaths(t.TempDir())})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	defer reg.Close(context.Background())
	sig, _ := SignPackage(sk, []byte(manifest), edgeNoopWasm)
	if err := reg.InstallFromBytes(context.Background(), InstallParams{
		PluginID: "com.example.scopes", Version: "1.0.0",
		PublisherPubkey: []byte(EncodePublicKey(pk, "")), Manifest: []byte(manifest),
		Wasm: edgeNoopWasm, Signature: sig,
		GrantedCapabilities: []CapabilityID{CapFSRead},
	}, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	got := reg.List()
	if len(got) != 1 {
		t.Fatalf("List = %d entries", len(got))
	}
	want := []CapabilityScope{
		{Family: "log"}, {Family: "kv"},
		{Family: "exec", Commands: []string{"/usr/bin/id"}},
		{Family: "fs.read", Paths: []string{"/etc", "/var/log"}},
	}
	if scopes := ScopesFromProto(got[0].GetDeclaredScopes()); !reflect.DeepEqual(scopes, want) {
		t.Errorf("declared scopes = %+v, want %+v", scopes, want)
	}
	if caps := got[0].GetCapabilities(); len(caps) == 0 {
		t.Errorf("granted capabilities missing: %v", caps)
	}
}
