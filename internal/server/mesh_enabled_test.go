package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// The server has no mesh node, and so no mesh route and no mDNS, until an
// admin turns the mesh on (#569).
func TestMeshRunsOnlyWhenEnabled(t *testing.T) {
	db, _ := newBootstrapTestDB(t)
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg := &config.Options{MeshProjectID: storage.DefaultProjectID}
	start := func() bool {
		return startMeshIfEnabled(ctx, db, pki.New(db), cfg, "", settings.New(db, cfg)) != nil
	}

	if start() {
		t.Fatal("the mesh runs in a new deployment")
	}
	for key, value := range map[string]string{settings.KeyMeshDiscoveryLAN: "false", settings.KeyMeshEnabled: "true"} {
		if err := db.AdminSettings().Upsert(ctx, key, value, storage.SystemUserID, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if !start() {
		t.Fatal("the mesh does not run though it is on")
	}
}
