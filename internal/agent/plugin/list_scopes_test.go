package plugin

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The agent reports the installed manifest's declared scopes in List
// so the server can diff an upgrade against them, and the words of the plugin.
func TestList_ReportsDeclaredScopes(t *testing.T) {
	sk, pk, _ := pluginbundle.GenerateKeyPair()
	manifest := strings.Replace(installManifestFor("com.example.scopes", "1.0.0", pluginbundle.HumanKeyID(pk)),
		"resources:", "capabilities:\n  kv: true\n  fs.read: { paths: [/etc, /var/log] }\n  exec: { commands: [/usr/bin/id] }\ntranslations: { zh: { name: 范围 } }\nresources:", 1)
	reg, err := New(Options{Paths: NewPaths(t.TempDir())})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	defer reg.Close(context.Background())
	sig, _ := pluginbundle.SignPackage(sk, []byte(manifest), edgeNoopWasm)
	if err := reg.InstallFromBytes(context.Background(), InstallParams{
		PluginID: "com.example.scopes", Version: "1.0.0",
		PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")), Manifest: []byte(manifest),
		Wasm: edgeNoopWasm, Signature: sig,
		GrantedCapabilities: []pluginbundle.CapabilityID{pluginbundle.CapFSRead},
	}, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	got := reg.List()
	if len(got) != 1 {
		t.Fatalf("List = %d entries", len(got))
	}
	want := []pluginbundle.CapabilityScope{
		{Family: "log"}, {Family: "kv"},
		{Family: "exec", Commands: []string{"/usr/bin/id"}},
		{Family: "fs.read", Paths: []string{"/etc", "/var/log"}},
	}
	if scopes := pluginbundle.ScopesFromProto(got[0].GetDeclaredScopes()); !reflect.DeepEqual(scopes, want) {
		t.Errorf("declared scopes = %+v, want %+v", scopes, want)
	}
	if m := got[0].GetMethods(); !reflect.DeepEqual(m, []string{"noop"}) {
		t.Errorf("methods = %v", m)
	}
	if name := got[0].GetTranslations()["zh"].GetName(); name != "范围" {
		t.Errorf("name in Chinese = %q", name)
	}
	// Saved settings are for a digest: that of an older agent, which sends no words.
	old, _ := proto.Clone(got[0]).(*v2pb.PluginInfo)
	old.Description, old.Translations, old.Digest, old.Enabled = "", nil, "", false
	if got[0].GetDigest() != digestOf(old) {
		t.Error("the digest covers the words")
	}
	if caps := got[0].GetCapabilities(); len(caps) == 0 {
		t.Errorf("granted capabilities missing: %v", caps)
	}
}
