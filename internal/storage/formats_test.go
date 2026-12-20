package storage_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestFormatReadByAll(t *testing.T) {
	newer := storage.Replica{ID: "a", Formats: storage.ReadableFormats()}
	older := storage.Replica{ID: "b"}
	for _, tc := range []struct {
		name string
		live []storage.Replica
		want bool
	}{
		{"mixed versions", []storage.Replica{newer, older}, false},
		{"all new", []storage.Replica{newer, {ID: "c", Formats: storage.ReadableFormats()}}, true},
		{"one new replica", []storage.Replica{newer}, true},
		{"no live rows", nil, false},
	} {
		if got := storage.FormatReadByAll(tc.live, storage.FormatEnvGzip); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestReplicaFormats_OnlyFromTheCurrentBoot(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.Replicas().Heartbeat(ctx, storage.Replica{
		ID: "a", BootID: "1", StartedAt: now, HeartbeatAt: now, Formats: []string{"x", "y"},
	}); err != nil {
		t.Fatal(err)
	}
	live, err := db.Replicas().Live(ctx, now.Add(-time.Second))
	if err != nil || len(live) != 1 || len(live[0].Formats) != 2 || live[0].Formats[1] != "y" {
		t.Fatalf("live = %+v, %v", live, err)
	}
	// An older server's heartbeat updates boot_id but not the formats.
	if _, err := db.ExecContext(ctx, `UPDATE server_replicas SET boot_id = '2' WHERE id = 'a'`); err != nil {
		t.Fatal(err)
	}
	live, err = db.Replicas().Live(ctx, now.Add(-time.Second))
	if err != nil || len(live) != 1 || live[0].Formats != nil {
		t.Fatalf("live after an older boot = %+v, %v", live, err)
	}
}

func TestEnvSnapshots_FormatGate(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		gate storage.FormatGate // nil: a single server
		want string
	}{
		{"single server", nil, "gzip+base64"},
		{"cluster, an older replica live", func(context.Context, string) bool { return false }, ""},
		{"cluster, every replica reads it", func(_ context.Context, f string) bool { return f == storage.FormatEnvGzip }, "gzip+base64"},
	} {
		db := newTestDB(t)
		if tc.gate != nil {
			db.SetFormatGate(tc.gate)
		}
		admin := seedUser(t, db, "admin", user.RoleAdmin)
		proj := seedProject(t, db, "prod", "Production", admin)
		host := seedHostForInventoryTest(t, db, proj, "alpha")
		payload := bigEnvPayload(50)
		if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
			HostID: host.ID, ProjectID: proj.ID, CollectedAtUnix: 1, UpdatedAtUnix: 1, Payload: payload,
		}); err != nil {
			t.Fatal(err)
		}
		var enc string
		if err := db.QueryRowContext(ctx, `SELECT payload_encoding FROM host_env_snapshots WHERE host_id = ?`,
			host.ID).Scan(&enc); err != nil {
			t.Fatal(err)
		}
		if enc != tc.want {
			t.Errorf("%s: encoding %q, want %q", tc.name, enc, tc.want)
		}
		got, err := db.EnvSnapshots().Get(ctx, host.ID)
		if err != nil || !bytes.Equal(got.Payload, payload) {
			t.Errorf("%s: payload did not round-trip: %v", tc.name, err)
		}
	}
}
