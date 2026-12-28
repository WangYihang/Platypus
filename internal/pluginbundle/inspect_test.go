package pluginbundle

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestInspectBundle(t *testing.T) {
	_, pk, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	pub := []byte(EncodePublicKey(pk, ""))
	manifest := []byte(strings.Replace(validManifest, "RWQTESTKEY00000000", HumanKeyID(pk), 1))

	info, err := InspectBundle(manifest, pub)
	if err != nil {
		t.Fatalf("InspectBundle: %v", err)
	}
	// `plugin sign --set-key-id` spells the id in the other byte order.
	other, err := InspectBundle(SetKeyID(manifest, pk), pub)
	if err != nil || other.ManifestKeyID != info.PublisherKeyID {
		t.Fatalf("the manifest names %q, the key is %s, err = %v", other.ManifestKeyID, info.PublisherKeyID, err)
	}
	if info.ID != "com.example.nginx-status" || info.Version != "1.4.2" || info.PublisherKeyID != HumanKeyID(pk) {
		t.Fatalf("info = %+v", info)
	}
	want := []CapabilityScope{
		{Family: "log"}, {Family: "kv"},
		{Family: "exec", Commands: []string{"/usr/sbin/nginx"}},
		{Family: "fs.read", Paths: []string{"/etc/nginx"}},
	}
	if !reflect.DeepEqual(info.Capabilities, want) {
		t.Fatalf("capabilities = %+v, want %+v", info.Capabilities, want)
	}
}

func TestInspectBundleWithoutKey(t *testing.T) {
	info, err := InspectBundle([]byte(validManifest), nil)
	if err != nil || info.ManifestKeyID != "RWQTESTKEY00000000" || info.PublisherKeyID != "" {
		t.Fatalf("info = %+v, err = %v", info, err)
	}
}

func TestInspectBundleKeyMismatch(t *testing.T) {
	_, pk, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	info, err := InspectBundle([]byte(validManifest), []byte(EncodePublicKey(pk, "")))
	if !errors.Is(err, ErrPublisherKeyIDMismatch) || info == nil || info.PublisherKeyID != HumanKeyID(pk) {
		t.Fatalf("info = %+v, err = %v", info, err)
	}
}

func TestInspectBundleRejects(t *testing.T) {
	if _, err := InspectBundle([]byte("id: [unterminated"), nil); err == nil {
		t.Fatal("bad yaml: want error")
	}
	if _, err := InspectBundle([]byte(validManifest), []byte("not a key")); err == nil {
		t.Fatal("bad key: want error")
	}
}
