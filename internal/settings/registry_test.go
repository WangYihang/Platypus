package settings_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/website"
)

func newTestDB(t *testing.T) *storage.DB {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedAdminUser(t *testing.T, db *storage.DB, id string) {
	t.Helper()
	u := &user.User{
		ID:           id,
		Username:     id,
		PasswordHash: "hash",
		Role:         user.RoleAdmin,
		CreatedAt:    time.Now().UTC(),
	}
	if err := db.Users().Create(context.Background(), u); err != nil {
		t.Fatalf("seed user: %v", err)
	}
}

// ------------------- resolution chain tests -------------------

func TestRegistry_DefaultWhenNoConfigOrDB(t *testing.T) {
	db := newTestDB(t)
	reg := settings.New(db, nil)

	if got := reg.PATDefaultTTL(); got != settings.DefaultPATDefaultTTL {
		t.Errorf("PATDefaultTTL default = %v, want %v", got, settings.DefaultPATDefaultTTL)
	}
	if got := reg.DistributorChannel(); got != settings.DefaultDistributorChannel {
		t.Errorf("DistributorChannel default = %q, want %q", got, settings.DefaultDistributorChannel)
	}
	if got := reg.DistributorPresignedTTL(); got != settings.DefaultPresignedTTL {
		t.Errorf("DistributorPresignedTTL default = %v, want %v", got, settings.DefaultPresignedTTL)
	}
}

func TestRegistry_DBOverrideWinsOverDefault(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	reg := settings.New(db, nil)

	ctx := context.Background()
	if err := reg.Set(ctx, settings.KeyAuthPATDefaultTTL, "60", "admin"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := reg.PATDefaultTTL(); got != 60*time.Second {
		t.Errorf("PATDefaultTTL after Set = %v, want 60s", got)
	}
}

func TestRegistry_ResetRevertsToDefault(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	reg := settings.New(db, nil)

	ctx := context.Background()
	if err := reg.Set(ctx, settings.KeyAuthPATDefaultTTL, "60", "admin"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if reg.PATDefaultTTL() != 60*time.Second {
		t.Fatal("precondition: override not applied")
	}
	if err := reg.Reset(ctx, settings.KeyAuthPATDefaultTTL, "admin"); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if got := reg.PATDefaultTTL(); got != settings.DefaultPATDefaultTTL {
		t.Errorf("PATDefaultTTL after Reset = %v, want default", got)
	}
}

// ------------------- cache tests -------------------

func TestRegistry_SetInvalidatesCache(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	reg := settings.New(db, nil)

	// First read populates cache with default.
	before := reg.PATDefaultTTL()
	if before != settings.DefaultPATDefaultTTL {
		t.Fatalf("precondition: %v", before)
	}
	// Set should invalidate; next read sees DB value.
	if err := reg.Set(context.Background(), settings.KeyAuthPATDefaultTTL, "30", "admin"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := reg.PATDefaultTTL(); got != 30*time.Second {
		t.Errorf("post-Set = %v, want 32s (cache not invalidated?)", got)
	}
}

// ------------------- write validation -------------------

func TestRegistry_SetRejectsUnknownKey(t *testing.T) {
	db := newTestDB(t)
	reg := settings.New(db, nil)
	err := reg.Set(context.Background(), "not.a.real.key", "1", "admin")
	if !errors.Is(err, settings.ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
}

func TestRegistry_SetRejectsWrongType(t *testing.T) {
	db := newTestDB(t)
	reg := settings.New(db, nil)

	cases := []struct {
		key string
		raw string
	}{
		{settings.KeyAuthPATDefaultTTL, "\"fifteen\""}, // string where duration expected
		{settings.KeyEnrollmentRequireApproval, "42"},  // number where bool expected
		{settings.KeyDistributorChannel, "true"},       // bool where string expected
	}
	for _, c := range cases {
		err := reg.Set(context.Background(), c.key, c.raw, "admin")
		if !errors.Is(err, settings.ErrBadValue) {
			t.Errorf("Set(%s,%s) err = %v, want ErrBadValue", c.key, c.raw, err)
		}
	}
}

func TestRegistry_SetRejectsNegativeDuration(t *testing.T) {
	db := newTestDB(t)
	reg := settings.New(db, nil)
	err := reg.Set(context.Background(), settings.KeyAuthPATDefaultTTL, "-10", "admin")
	if !errors.Is(err, settings.ErrBadValue) {
		t.Fatalf("err = %v, want ErrBadValue", err)
	}
}

// ------------------- describe tests -------------------

func TestRegistry_DescribeAll(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	reg := settings.New(db, nil)

	// Override one key via Set so we can assert source="db" for it.
	if err := reg.Set(context.Background(), settings.KeyDistributorChannel, "\"beta\"", "admin"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	descs, err := reg.DescribeAll(context.Background())
	if err != nil {
		t.Fatalf("DescribeAll: %v", err)
	}
	byKey := map[string]settings.SettingDescriptor{}
	for _, d := range descs {
		if _, twice := byKey[d.Key]; twice {
			t.Errorf("%s is described twice", d.Key)
		}
		if (d.Type == "choice") != (len(d.Options) > 0) {
			t.Errorf("%s of type %s has the options %v", d.Key, d.Type, d.Options)
		}
		if d.Type == "" || d.Section == "" || d.Label == "" || d.Description == "" || d.DefaultValue == nil {
			t.Errorf("%s is not described in full: %+v", d.Key, d)
		}
		byKey[d.Key] = d
	}

	channel := byKey[settings.KeyDistributorChannel]
	if channel.Source != "db" {
		t.Errorf("channel source = %q, want db", channel.Source)
	}
	if channel.DBValue != "beta" {
		t.Errorf("channel db = %v, want beta", channel.DBValue)
	}
	if channel.Effective != "beta" {
		t.Errorf("channel effective = %v, want beta", channel.Effective)
	}

	// A key with no YAML and no DB should report source="default".
	if ttl := byKey[settings.KeyAuthPATDefaultTTL]; ttl.Source != "default" {
		t.Errorf("source = %q, want default", ttl.Source)
	}

	// Boolean settings are described from their registered default.
	unknown := byKey[settings.KeyPluginsAllowUnknownPublishers]
	if unknown.DefaultValue != false || unknown.Effective != false || unknown.Source != "default" {
		t.Errorf("allow unknown publishers = %+v, want default false", unknown)
	}
	if approval := byKey[settings.KeyEnrollmentRequireApproval]; approval.DefaultValue != true || approval.Effective != true {
		t.Errorf("require approval = %+v, want true", approval)
	}
}

func TestRegistry_PluginsAllowUnknownPublishers(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	reg := settings.New(db, nil)
	if reg.PluginsAllowUnknownPublishers() {
		t.Fatal("default: want false on a fresh database")
	}
	if err := reg.Set(context.Background(), settings.KeyPluginsAllowUnknownPublishers, "true", "admin"); err != nil {
		t.Fatal(err)
	}
	if !reg.PluginsAllowUnknownPublishers() {
		t.Fatal("after Set true: want true")
	}
}

func TestRegistry_RecordingSettings(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	reg := settings.New(db, nil)
	// Defaults: record, keep forever (#519: nothing is deleted unless
	// an admin opts in).
	if !reg.RecordingEnabled() || reg.RecordingRetentionDays() != 0 {
		t.Fatalf("defaults = %v, %d", reg.RecordingEnabled(), reg.RecordingRetentionDays())
	}
	ctx := context.Background()
	if err := reg.Set(ctx, settings.KeyRecordingsEnabled, "false", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Set(ctx, settings.KeyRecordingsRetentionDays, "90", "admin"); err != nil {
		t.Fatal(err)
	}
	if reg.RecordingEnabled() || reg.RecordingRetentionDays() != 90 {
		t.Fatalf("after Set = %v, %d", reg.RecordingEnabled(), reg.RecordingRetentionDays())
	}
}

func TestRegistry_InventoryLifecycleSettings(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	reg := settings.New(db, nil)
	if got := reg.InventoryHistoryRetentionDays(); got != settings.DefaultInventoryHistoryRetentionDays {
		t.Fatalf("retention default = %d", got)
	}
	if got := reg.InventoryHistoryMaxEntriesPerHost(); got != settings.DefaultInventoryHistoryMaxEntriesPerHost {
		t.Fatalf("cap default = %d", got)
	}
	ctx := context.Background()
	if err := reg.Set(ctx, settings.KeyInventoryHistoryRetentionDays, "7", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Set(ctx, settings.KeyInventoryHistoryMaxEntriesPerHost, "0", "admin"); err != nil {
		t.Fatal(err)
	}
	if got := reg.InventoryHistoryRetentionDays(); got != 7 {
		t.Fatalf("retention = %d, want 7", got)
	}
	if got := reg.InventoryHistoryMaxEntriesPerHost(); got != 0 {
		t.Fatalf("cap = %d, want 0", got)
	}
	descs, err := reg.DescribeAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range descs {
		if d.Key == settings.KeyInventoryHistoryRetentionDays && (d.Effective != int64(7) || d.DefaultValue != int64(180)) {
			t.Fatalf("descriptor = %+v", d)
		}
	}
}

// The official plugin directory is a setting only where the website has an
// address, and off by default.
func TestRegistry_PluginsOfficialIndex(t *testing.T) {
	defer func(was string) { website.Address = was }(website.Address)
	for address, want := range map[string]bool{"": false, "https://example.org": true} {
		website.Address = address
		db := newTestDB(t)
		seedAdminUser(t, db, "admin")
		reg := settings.New(db, nil)
		descs, err := reg.DescribeAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(descs, func(d settings.SettingDescriptor) bool { return d.Key == settings.KeyPluginsOfficialIndex }); got != want {
			t.Errorf("website %q: listed = %v", address, got)
		}
		if reg.PluginsOfficialIndex() {
			t.Error("on by default")
		}
		if err := reg.Set(t.Context(), settings.KeyPluginsOfficialIndex, "true", "admin"); (err == nil) != want || reg.PluginsOfficialIndex() != want {
			t.Errorf("website %q: set = %v, on = %v", address, err, reg.PluginsOfficialIndex())
		}
	}
}

// What an older version stored under a key that is gone does no harm.
func TestRegistry_StoredKeyThatIsGone(t *testing.T) {
	db := newTestDB(t)
	seedAdminUser(t, db, "admin")
	if err := db.AdminSettings().Upsert(context.Background(), "mesh.enabled", "true", "admin", time.Now()); err != nil {
		t.Fatal(err)
	}
	reg := settings.New(db, nil)
	list, err := reg.DescribeAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if d.Key == "mesh.enabled" {
			t.Error("listed")
		}
	}
	if err := reg.Set(context.Background(), "mesh.enabled", "true", "admin"); !errors.Is(err, settings.ErrUnknownKey) {
		t.Errorf("Set = %v, want ErrUnknownKey", err)
	}
}

// A server of v2.3.0 may have stored values for settings that are gone.
func TestRegistry_RemoveOld(t *testing.T) {
	ctx, db := context.Background(), newTestDB(t)
	seedAdminUser(t, db, "admin")
	for key, value := range map[string]string{"auth.access_token_ttl": "60", "auth.refresh_token_ttl": `"?"`, settings.KeyAuthPATDefaultTTL: "30"} {
		if err := db.AdminSettings().Upsert(ctx, key, value, "admin", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	reg := settings.New(db, nil)
	if _, err := reg.DescribeAll(ctx); err != nil {
		t.Fatalf("beside an old value: %v", err)
	}
	if got, err := reg.RemoveOld(ctx); err != nil || len(got) != 2 {
		t.Fatalf("removed %v, %v", got, err)
	}
	if got, err := reg.RemoveOld(ctx); err != nil || len(got) != 0 {
		t.Fatalf("the second time %v, %v", got, err)
	}
	if rows, err := db.AdminSettings().All(ctx); err != nil || len(rows) != 1 || reg.PATDefaultTTL() != 30*time.Second {
		t.Fatalf("left: %v, %v", rows, err)
	}
	if err := reg.Set(ctx, "auth.access_token_ttl", "60", "admin"); !errors.Is(err, settings.ErrUnknownKey) {
		t.Fatalf("err = %v", err)
	}
}
