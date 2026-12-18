package storage_test

import (
	"context"
	"sync"
	"testing"
	"time"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func seedInstallToken(t *testing.T, db *storage.DB, id, projectID, userID string,
	secret []byte, ttl time.Duration) *storage.InstallDownloadToken {
	t.Helper()
	tok := &storage.InstallDownloadToken{
		DownloadID:     id,
		SecretHash:     hashBytes(secret),
		ProjectID:      projectID,
		IssuedByUser:   userID,
		IssuedAt:       time.Now().UTC(),
		ExpiresAt:      time.Now().Add(ttl).UTC(),
		ServerEndpoint: "127.0.0.1:13337",
		PATTTLSeconds:  3600,
	}
	if err := db.InstallDownloadTokens().Create(context.Background(), tok); err != nil {
		t.Fatalf("seedInstallToken: %v", err)
	}
	return tok
}

func TestInstallTokens_CreateGetStatus(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)

	tok := seedInstallToken(t, db, "dl_abc", proj.ID, admin.ID, []byte("s"), 5*time.Minute)
	got, err := db.InstallDownloadTokens().Get(context.Background(), tok.DownloadID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ServerEndpoint != "127.0.0.1:13337" {
		t.Fatalf("ServerEndpoint = %q", got.ServerEndpoint)
	}
	if got.Status(time.Now()) != storage.InstallDownloadPending {
		t.Fatalf("Status = %v; want pending", got.Status(time.Now()))
	}
}

// Migration 000031 added baseline_plugin_ids. Ensure round-trip works
// (slice in, slice back), with both populated and empty cases. Empty
// returns nil (vs. []string{}) by convention so callers can distinguish
// "no baseline provided" from "explicit empty baseline" — both behave
// the same downstream but the nil form keeps logs cleaner.
func TestInstallTokens_BaselinePluginIDs_Roundtrip(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)

	// With a baseline (minimal PluginSpec — id-only, no caps/config).
	tok := &storage.InstallDownloadToken{
		DownloadID:     "dl_with_baseline",
		SecretHash:     hashBytes([]byte("s")),
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		IssuedAt:       time.Now().UTC(),
		ExpiresAt:      time.Now().Add(time.Hour).UTC(),
		ServerEndpoint: "127.0.0.1:13337",
		PATTTLSeconds:  3600,
		PluginSpecs: []storage.PluginSpec{
			{PluginID: "com.platypus.sys-info"},
			{PluginID: "com.platypus.sys-listdir"},
		},
	}
	if err := db.InstallDownloadTokens().Create(context.Background(), tok); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := db.InstallDownloadTokens().Get(context.Background(), tok.DownloadID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(got.PluginSpecs) != 2 ||
		got.PluginSpecs[0].PluginID != "com.platypus.sys-info" ||
		got.PluginSpecs[1].PluginID != "com.platypus.sys-listdir" {
		t.Fatalf("PluginSpecs = %+v", got.PluginSpecs)
	}

	// Without a baseline → nil round-trip.
	plain := seedInstallToken(t, db, "dl_no_baseline", proj.ID, admin.ID, []byte("s"), time.Hour)
	got2, err := db.InstallDownloadTokens().Get(context.Background(), plain.DownloadID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got2.PluginSpecs != nil {
		t.Fatalf("PluginSpecs = %v; want nil", got2.PluginSpecs)
	}
}

// TestInstallTokens_PluginSpecs_RoundtripPreservesRichFields: the
// rich PluginSpec shape (version + granted_capabilities +
// config_overrides + schema_version) round-trips through the
// install_download_tokens.plugin_specs JSON column without loss.
// Pinning this is the whole point of PR 3 — until now the
// enrollment.Service only handed [string] of plugin ids to
// storage; PR 3 plumbs the rich shape end-to-end so the wire path
// (PR 3.5+) has data to forward.
func TestInstallTokens_PluginSpecs_RoundtripPreservesRichFields(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)

	tok := &storage.InstallDownloadToken{
		DownloadID:     "dl_rich",
		SecretHash:     hashBytes([]byte("s")),
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		IssuedAt:       time.Now().UTC(),
		ExpiresAt:      time.Now().Add(time.Hour).UTC(),
		ServerEndpoint: "127.0.0.1:13337",
		PATTTLSeconds:  3600,
		PluginSpecs: []storage.PluginSpec{
			{
				PluginID:            "com.example.syslog",
				Version:             "1.4.0",
				GrantedCapabilities: []agentplugin.CapabilityID{"net.dial"},
				ConfigOverrides:     []byte(`{"destination":"udp://10.0.0.1:514"}`),
				SchemaVersion:       1,
			},
			{PluginID: "com.example.sysinfo"},
		},
	}
	if err := db.InstallDownloadTokens().Create(context.Background(), tok); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := db.InstallDownloadTokens().Get(context.Background(), tok.DownloadID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if len(got.PluginSpecs) != 2 {
		t.Fatalf("PluginSpecs len = %d, want 2", len(got.PluginSpecs))
	}
	first := got.PluginSpecs[0]
	if first.PluginID != "com.example.syslog" || first.Version != "1.4.0" {
		t.Fatalf("first.identity = %+v", first)
	}
	if len(first.GrantedCapabilities) != 1 || first.GrantedCapabilities[0] != "net.dial" {
		t.Fatalf("first.caps = %v", first.GrantedCapabilities)
	}
	if string(first.ConfigOverrides) != `{"destination":"udp://10.0.0.1:514"}` {
		t.Fatalf("first.config = %s", first.ConfigOverrides)
	}
	if first.SchemaVersion != 1 {
		t.Fatalf("first.schema_version = %d", first.SchemaVersion)
	}
}

// Happy path: secret matches, TryConsume records consumer metadata +
// linked PAT id, status flips to consumed, and nothing is deleted.
func TestInstallTokens_TryConsume_Success(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)

	secret := []byte("single-use")
	seedInstallToken(t, db, "dl_ok", proj.ID, admin.ID, secret, 5*time.Minute)
	// consumed_pat_id FKs to enrollment_tokens — seed the row so TryConsume
	// can persist the linkage on success.
	seedEnrollmentToken(t, db, "plt_minted", proj.ID, admin.ID, []byte("x"), time.Hour, 1)
	seedEnrollmentToken(t, db, "plt_other", proj.ID, admin.ID, []byte("y"), time.Hour, 1)

	got, outcome, err := db.InstallDownloadTokens().TryConsume(
		context.Background(), "dl_ok", secret, "10.0.0.1", "curl/8.0",
		"plt_minted", time.Now())
	if err != nil {
		t.Fatalf("TryConsume: %v", err)
	}
	if outcome != "success" {
		t.Fatalf("outcome = %q; want success", outcome)
	}
	if got.ConsumedPATID != "plt_minted" {
		t.Fatalf("ConsumedPATID = %q", got.ConsumedPATID)
	}
	if got.Status(time.Now()) != storage.InstallDownloadConsumed {
		t.Fatalf("Status = %v; want consumed", got.Status(time.Now()))
	}

	// Replay → already_consumed; the original row remains intact.
	again, outcome, err := db.InstallDownloadTokens().TryConsume(
		context.Background(), "dl_ok", secret, "10.0.0.2", "curl/8.0",
		"plt_other", time.Now())
	if err != nil {
		t.Fatalf("replay err: %v", err)
	}
	if outcome != "already_consumed" {
		t.Fatalf("replay outcome = %q", outcome)
	}
	if again.ConsumedPATID != "plt_minted" {
		t.Fatal("replay overwrote original ConsumedPATID")
	}
}

func TestInstallTokens_TryConsume_Classifications(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	ctx := context.Background()

	t.Run("unknown_id", func(t *testing.T) {
		_, outcome, err := db.InstallDownloadTokens().TryConsume(ctx, "dl_nope", []byte("x"), "", "", "", time.Now())
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if outcome != "unknown_id" {
			t.Fatalf("outcome = %q", outcome)
		}
	})

	t.Run("invalid_secret", func(t *testing.T) {
		seedInstallToken(t, db, "dl_bad", proj.ID, admin.ID, []byte("right"), time.Minute)
		_, outcome, _ := db.InstallDownloadTokens().TryConsume(ctx, "dl_bad", []byte("wrong"), "", "", "", time.Now())
		if outcome != "invalid_secret" {
			t.Fatalf("outcome = %q", outcome)
		}
	})

	t.Run("expired", func(t *testing.T) {
		seedInstallToken(t, db, "dl_old", proj.ID, admin.ID, []byte("x"), -time.Minute)
		_, outcome, _ := db.InstallDownloadTokens().TryConsume(ctx, "dl_old", []byte("x"), "", "", "", time.Now())
		if outcome != "expired" {
			t.Fatalf("outcome = %q", outcome)
		}
	})

	t.Run("revoked", func(t *testing.T) {
		seedInstallToken(t, db, "dl_rev", proj.ID, admin.ID, []byte("x"), time.Minute)
		if err := db.InstallDownloadTokens().Revoke(ctx, "dl_rev", admin.ID, "leaked", time.Now()); err != nil {
			t.Fatalf("Revoke: %v", err)
		}
		_, outcome, _ := db.InstallDownloadTokens().TryConsume(ctx, "dl_rev", []byte("x"), "", "", "", time.Now())
		if outcome != "revoked" {
			t.Fatalf("outcome = %q", outcome)
		}
	})
}

// Two concurrent curls hitting the same install link: exactly one must
// record `success`, the other must see `already_consumed`. Mirrors the
// PAT redemption race test.
func TestInstallTokens_TryConsume_Concurrent(t *testing.T) {
	db := newTestDBFile(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	secret := []byte("race-me")
	seedInstallToken(t, db, "dl_race", proj.ID, admin.ID, secret, 5*time.Minute)
	// Seed a real PAT too — consumed_pat_id has an FK into enrollment_tokens,
	// so handing TryConsume a fake id would short-circuit with a
	// constraint failure instead of exercising the race logic.
	seedEnrollmentToken(t, db, "plt_fake", proj.ID, admin.ID, []byte("unused"), time.Hour, 1)

	const N = 8
	var wg sync.WaitGroup
	outcomes := make([]storage.InstallTokenOutcome, N)
	errs := make([]error, N)
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, o, err := db.InstallDownloadTokens().TryConsume(
				context.Background(), "dl_race", secret, "1.1.1.1", "ua",
				"plt_fake", time.Now())
			outcomes[idx] = o
			errs[idx] = err
		}(i)
	}
	close(start)
	wg.Wait()

	successes := 0
	for i, o := range outcomes {
		if errs[i] != nil {
			t.Errorf("goroutine %d err: %v", i, errs[i])
			continue
		}
		switch o {
		case "success":
			successes++
		case "already_consumed":
		default:
			t.Errorf("unexpected outcome %q", o)
		}
	}
	if successes != 1 {
		t.Fatalf("successes = %d; want exactly 1", successes)
	}
}

func TestInstallDownloadEvents_RecordUnknownID(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	// Scanning-attack scenario: event against a download_id that doesn't
	// exist in install_download_tokens. Must be accepted (no FK).
	err := db.InstallDownloadEvents().Record(ctx, &storage.InstallDownloadEvent{
		At: time.Now().UTC(), DownloadID: "dl_fake", ClientIP: "attacker",
		Outcome: "unknown_id",
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	evts, err := db.InstallDownloadEvents().ListByDownload(ctx, "dl_fake", 10)
	if err != nil {
		t.Fatalf("ListByDownload: %v", err)
	}
	if len(evts) != 1 {
		t.Fatalf("len = %d", len(evts))
	}
}

// A reusable install link burns one use per fetch, stays active while
// it has uses left, and refuses further fetches once max_uses is
// reached. Every minted PAT stays linked to the parent link.
func TestInstallTokens_TryConsume_MultiUse(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	ctx := context.Background()

	secret := []byte("multi-use")
	tok := &storage.InstallDownloadToken{
		DownloadID:     "dl_multi",
		SecretHash:     hashBytes(secret),
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		IssuedAt:       time.Now().UTC(),
		ExpiresAt:      time.Now().Add(time.Hour).UTC(),
		ServerEndpoint: "127.0.0.1:13337",
		PATTTLSeconds:  3600,
		MaxUses:        3,
	}
	if err := db.InstallDownloadTokens().Create(ctx, tok); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := db.InstallDownloadTokens().Get(ctx, tok.DownloadID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.MaxUses != 3 || got.Uses != 0 {
		t.Fatalf("uses/max = %d/%d; want 0/3", got.Uses, got.MaxUses)
	}
	if got.Status(time.Now()) != storage.InstallDownloadPending {
		t.Fatalf("initial status = %v; want pending", got.Status(time.Now()))
	}

	pats := []string{"plt_u1", "plt_u2", "plt_u3", "plt_u4"}
	for _, p := range pats {
		seedEnrollmentToken(t, db, p, proj.ID, admin.ID, []byte("x"), time.Hour, 1)
	}

	for i := 0; i < 3; i++ {
		got, outcome, err := db.InstallDownloadTokens().TryConsume(
			ctx, "dl_multi", secret, "10.0.0.1", "curl/8.0", pats[i], time.Now())
		if err != nil {
			t.Fatalf("TryConsume %d: %v", i+1, err)
		}
		if outcome != storage.InstallOutcomeSuccess {
			t.Fatalf("use %d outcome = %q; want success", i+1, outcome)
		}
		if got.Uses != i+1 || got.MaxUses != 3 {
			t.Fatalf("use %d uses/max = %d/%d", i+1, got.Uses, got.MaxUses)
		}
		if i < 2 {
			if got.Status(time.Now()) != storage.InstallDownloadActive {
				t.Fatalf("use %d status = %v; want active", i+1, got.Status(time.Now()))
			}
		} else if got.Status(time.Now()) != storage.InstallDownloadConsumed {
			t.Fatalf("final status = %v; want consumed", got.Status(time.Now()))
		}

		parent, err := db.InstallDownloadTokens().GetByConsumedPATID(ctx, pats[i])
		if err != nil || parent.DownloadID != "dl_multi" {
			t.Fatalf("GetByConsumedPATID(%s) = %v, %v", pats[i], parent, err)
		}
	}

	fourth, outcome, err := db.InstallDownloadTokens().TryConsume(
		ctx, "dl_multi", secret, "10.0.0.1", "curl/8.0", pats[3], time.Now())
	if err != nil {
		t.Fatalf("fourth TryConsume: %v", err)
	}
	if outcome != storage.InstallOutcomeAlreadyConsumed {
		t.Fatalf("fourth outcome = %q; want already_consumed", outcome)
	}
	if fourth.Uses != 3 {
		t.Fatalf("fourth uses = %d; want 3 (unchanged)", fourth.Uses)
	}
	// The earlier PATs must still resolve to the parent link even
	// though consumed_pat_id now points at the latest one.
	for _, p := range pats[:3] {
		if parent, err := db.InstallDownloadTokens().GetByConsumedPATID(ctx, p); err != nil || parent.DownloadID != "dl_multi" {
			t.Fatalf("GetByConsumedPATID(%s) after full use = %v, %v", p, parent, err)
		}
	}
}

// Concurrent fetches against a max_uses > 1 link must consume exactly
// max_uses slots, never more.
func TestInstallTokens_TryConsume_ConcurrentMultiUse(t *testing.T) {
	db := newTestDBFile(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	secret := []byte("race-multi")
	tok := &storage.InstallDownloadToken{
		DownloadID:     "dl_race_multi",
		SecretHash:     hashBytes(secret),
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		IssuedAt:       time.Now().UTC(),
		ExpiresAt:      time.Now().Add(time.Hour).UTC(),
		ServerEndpoint: "127.0.0.1:13337",
		PATTTLSeconds:  3600,
		MaxUses:        3,
	}
	if err := db.InstallDownloadTokens().Create(context.Background(), tok); err != nil {
		t.Fatalf("Create: %v", err)
	}

	const N = 8
	pats := make([]string, N)
	for i := 0; i < N; i++ {
		pats[i] = "plt_race_multi_" + string(rune('a'+i))
		seedEnrollmentToken(t, db, pats[i], proj.ID, admin.ID, []byte("unused"), time.Hour, 1)
	}
	var wg sync.WaitGroup
	outcomes := make([]storage.InstallTokenOutcome, N)
	errs := make([]error, N)
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, o, err := db.InstallDownloadTokens().TryConsume(
				context.Background(), "dl_race_multi", secret, "1.1.1.1", "ua",
				pats[idx], time.Now())
			outcomes[idx] = o
			errs[idx] = err
		}(i)
	}
	close(start)
	wg.Wait()

	successes := 0
	for i, o := range outcomes {
		if errs[i] != nil {
			t.Errorf("goroutine %d err: %v", i, errs[i])
			continue
		}
		switch o {
		case storage.InstallOutcomeSuccess:
			successes++
		case storage.InstallOutcomeAlreadyConsumed:
		default:
			t.Errorf("unexpected outcome %q", o)
		}
	}
	if successes != 3 {
		t.Fatalf("successes = %d; want exactly 3", successes)
	}
	got, err := db.InstallDownloadTokens().Get(context.Background(), "dl_race_multi")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Uses != 3 {
		t.Fatalf("Uses = %d; want 3", got.Uses)
	}
}
