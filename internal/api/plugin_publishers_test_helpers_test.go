package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/storage"
)

// testPublisher is a generated publisher key (#475): installs need a
// manifest whose signature.key_id names the key sent with it.
type testPublisher struct {
	// Pubkey is the .pub file.
	Pubkey string
	KeyID  string
	sk     agentplugin.SecretKey
}

func newTestPublisher(t *testing.T) testPublisher {
	t.Helper()
	sk, pk, err := agentplugin.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return testPublisher{Pubkey: agentplugin.EncodePublicKey(pk, ""), KeyID: agentplugin.HumanKeyID(pk), sk: sk}
}

// sign is the .minisig file of a package.
func (p testPublisher) sign(t *testing.T, manifest, wasm []byte) []byte {
	t.Helper()
	sig, err := agentplugin.SignPackage(p.sk, manifest, wasm)
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

// manifestFor is a valid plugin.yaml for id@version signed by keyID.
func manifestFor(id, version, keyID string) []byte {
	m := strings.Replace(systemTestManifest, "id: com.platypus.sys-test", "id: "+id, 1)
	m = strings.Replace(m, "version: 1.0.0", "version: "+version, 1)
	return []byte(strings.Replace(m, "0000000000000000", keyID, 1))
}

// manifest is a valid plugin.yaml for id@version signed by p.
func (p testPublisher) manifest(id, version string) []byte { return manifestFor(id, version, p.KeyID) }

// trust stores p as trusted in db.
func (p testPublisher) trust(t *testing.T, db *storage.DB) {
	t.Helper()
	pk, _, err := agentplugin.LoadPublicKeyFromBytes([]byte(p.Pubkey))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.PluginPublishers().SetTrust(context.Background(), p.KeyID, agentplugin.PublicKeyLine(pk), "test", true, "user:test", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
}

// jsonString is s as a JSON string literal.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
