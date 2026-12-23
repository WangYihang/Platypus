package pluginbundle

import (
	"os"
	"path/filepath"
	"testing"
)

// The compiled-in system publisher key must be the key the server
// ships its system plugins with.
func TestSystemPublisherKeyMatchesEmbedded(t *testing.T) {
	disk, err := os.ReadFile(filepath.Join("..", "server", "sysplugins", "embedded", "system-plugins", "publisher.pub"))
	if err != nil {
		t.Fatalf("read embedded publisher.pub: %v", err)
	}
	want, wantID, err := LoadPublicKeyFromBytes(disk)
	if err != nil {
		t.Fatal(err)
	}
	_, gotID := SystemPublisher()
	if gotID != wantID || !IsSystemPublisherKey(want) {
		t.Fatalf("SystemPublisherKey (id %s) differs from embedded publisher.pub (id %s); update SystemPublisherKey", gotID, wantID)
	}
}
