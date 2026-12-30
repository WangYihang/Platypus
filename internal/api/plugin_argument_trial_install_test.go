package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const stagedSystemRoot = "../../internal/server/sysplugins/embedded/system-plugins"

func installFileCapsForTrial(t *testing.T) *plugin.Registry {
	t.Helper()
	const id = "com.platypus.sys-file-caps-linux"
	verDir := filepath.Join(stagedSystemRoot, id)
	entries, err := os.ReadDir(verDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("staged %s: %v (want one version)", verDir, err)
	}
	ver := entries[0].Name()
	wasm, err := os.ReadFile(filepath.Join(verDir, ver, "sys_file_caps_linux.wasm"))
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(verDir, ver, "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	paths := plugin.NewPaths(t.TempDir())
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.PublishersDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.PublisherKeyFile(pluginbundle.HumanKeyID(pk)),
		[]byte(pluginbundle.EncodePublicKey(pk, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestStr := rewriteManifestKey(string(manifestBytes), pluginbundle.HumanKeyID(pk))
	sig, err := pluginbundle.SignPackage(sk, []byte(manifestStr), wasm)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := plugin.New(plugin.Options{Paths: paths, SystemPublisherKey: []byte(pluginbundle.EncodePublicKey(pk, ""))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close(context.Background()) })
	if err := reg.InstallFromBytes(context.Background(), plugin.InstallParams{
		PluginID: id, Version: ver, PublisherPubkey: []byte(pluginbundle.EncodePublicKey(pk, "")),
		Manifest: []byte(manifestStr), Wasm: wasm, Signature: sig, Actor: "trial",
		GrantedCapabilities: []pluginbundle.CapabilityID{"exec"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return reg
}

func rewriteManifestKey(src, keyID string) string {
	const marker = "key_id:"
	idx := strings.Index(src, marker)
	if idx < 0 {
		return src
	}
	tail := src[idx+len(marker):]
	nl := strings.IndexByte(tail, '\n')
	if nl < 0 {
		return src
	}
	return src[:idx+len(marker)] + " " + keyID + tail[nl:]
}
