package operations

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// testPublisher is a publisher key for the trust tests.
type testPublisher struct {
	sk   pluginbundle.SecretKey
	pk   minisign.PublicKey
	file string // the .pub file
	id   string
}

func newTestPublisher() testPublisher {
	sk, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		panic(err)
	}
	p := publisherOf(pk)
	p.sk = sk
	return p
}

func publisherOf(pk minisign.PublicKey) testPublisher {
	return testPublisher{pk: pk, file: pluginbundle.EncodePublicKey(pk, ""), id: pluginbundle.HumanKeyID(pk)}
}

// bulkTestPublisher signs testBuild.
var bulkTestPublisher = newTestPublisher()

// systemTestPublisher is the compiled-in system key. Its secret half is
// not here, so while the test runs its builds pass without a signature.
func systemTestPublisher(t *testing.T) testPublisher {
	t.Helper()
	pk, _, err := pluginbundle.LoadPublicKeyFromBytes([]byte(pluginbundle.SystemPublisherKey))
	if err != nil {
		t.Fatal(err)
	}
	verify := verifyPackage
	verifyPackage = func(by minisign.PublicKey, manifest, wasm, sig []byte) (*pluginbundle.Manifest, error) {
		if pluginbundle.IsSystemPublisherKey(by) {
			return pluginbundle.ParseManifest(manifest)
		}
		return verify(by, manifest, wasm, sig)
	}
	t.Cleanup(func() { verifyPackage = verify })
	return publisherOf(pk)
}

// impostor is another key under p's key id.
func (p testPublisher) impostor() testPublisher {
	pk := p.pk
	pk.PublicKey[0] ^= 0xff
	return publisherOf(pk)
}

func manifestNaming(id, version, keyID string) []byte {
	return []byte(`api_version: 1
id: ` + id + `
name: Trust test
version: ` + version + `
author: { name: Test, email: test@example.com }
license: Apache-2.0
runtime:
  type: wasm
  entry: x.wasm
  abi: extism/1
  os_targets: [linux]
rpc:
  - name: noop
    request: { proto: Empty }
    response: { proto: Empty }
resources:
  max_memory_mb: 16
  max_invocation_ms: 5000
signature:
  algo: minisign-ed25519
  key_id: ` + keyID + `
  sig_file: x.wasm.minisig
`)
}

func (p testPublisher) manifest(id, version string) []byte { return manifestNaming(id, version, p.id) }

func (p testPublisher) build() *PluginBuild { return p.buildOf("com.example.trust") }

func (p testPublisher) buildOf(id string) *PluginBuild {
	return p.sign(id, "1.0.0", p.manifest(id, "1.0.0"), []byte("w"))
}

// listedBuild is a build that the marketplace index lists with p's key.
func (p testPublisher) listedBuild() *PluginBuild {
	b := p.build()
	b.ListedPubkey = []byte(p.file)
	return b
}

func (p testPublisher) seen(t *testing.T, db *storage.DB) {
	t.Helper()
	if _, err := db.PluginPublishers().RecordSeen(context.Background(), p.id, pluginbundle.PublicKeyLine(p.pk), "user:test", 1); err != nil {
		t.Fatal(err)
	}
}

// untrust records that an admin does not trust p.
func (p testPublisher) untrust(t *testing.T, db *storage.DB) {
	t.Helper()
	p.seen(t, db)
	if err := db.PluginPublishers().Untrust(context.Background(), p.id, "user:test", 2); err != nil {
		t.Fatal(err)
	}
}

// sign is a build of id@version with these files, signed by p; without
// a secret key (the system's, an impostor's) the signature is a fake.
func (p testPublisher) sign(id, version string, manifest, wasm []byte) *PluginBuild {
	sig := []byte("s")
	if p.sk.Ed25519 != nil {
		var err error
		if sig, err = pluginbundle.SignPackage(p.sk, manifest, wasm); err != nil {
			panic(err)
		}
	}
	return &PluginBuild{PluginID: id, Version: version, PublisherPubkey: []byte(p.file), Manifest: manifest, Wasm: wasm, Signature: sig}
}

func (p testPublisher) trust(t *testing.T, db *storage.DB) {
	t.Helper()
	if err := db.PluginPublishers().SetTrust(context.Background(), p.id, pluginbundle.PublicKeyLine(p.pk), "", true, "user:test", 1); err != nil {
		t.Fatal(err)
	}
}

func setAllowUnknown(t *testing.T, db *storage.DB, allow bool) {
	t.Helper()
	v := "false"
	if allow {
		v = "true"
	}
	if err := db.AdminSettings().Upsert(context.Background(), settings.KeyPluginsAllowUnknownPublishers, v, "u-global-admin", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}

// publisherFixture serves installs on hostA with a fake agent and
// records activity; pushed counts the installs that reached it.
func publisherFixture(t *testing.T) (*fixture, *activity.Recorder, *atomic.Int32) {
	t.Helper()
	f := newFixture(t)
	var pushed atomic.Int32
	links := fakePluginAgents(t, func(_ string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if emptyList(req, stream) {
			return
		}
		if req.GetInstall() != nil {
			pushed.Add(1)
			installReply(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
		}
	}, f.hostA.AgentID, f.dbA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	return f, rec, &pushed
}

func installBuild(f *fixture, b *PluginBuild, source string) (*PluginInstallOutcome, error) {
	return f.svc.InstallPlugin.Do(context.Background(), f.callers["admin"], &InstallPluginRequest{
		Project: "A", AgentID: f.hostA.AgentID, Source: source,
		Resolve: func(context.Context) (*PluginBuild, error) { return b, nil },
	})
}

func refusedCode(err error) string {
	var r *PluginPublisherRefused
	if errors.As(err, &r) && string(KindOf(err)) == r.Code {
		return r.Code
	}
	return ""
}

// The publisher gate of a single install: which keys go through, with
// which status in the activity row, and which are refused before the
// agent sees anything.
func TestInstallPluginPublisherGate(t *testing.T) {
	trusted, unknown, listed := newTestPublisher(), newTestPublisher(), newTestPublisher()
	cases := []struct {
		name   string
		setup  func(*testing.T, *fixture)
		build  func(*testing.T) *PluginBuild
		source string
		// status is the publisher_status recorded; code the refusal
		// code; kind the error kind of any other failure.
		status string
		code   string
		kind   apierror.Code
	}{
		{name: "trusted", setup: func(t *testing.T, f *fixture) { trusted.trust(t, f.db) },
			build: func(*testing.T) *PluginBuild { return trusted.build() }, status: PublisherTrusted},
		{name: "unknown refused on a fresh deployment",
			build: func(*testing.T) *PluginBuild { return unknown.build() }, code: CodePublisherNotTrusted},
		{name: "unknown refused when the setting is off", setup: func(t *testing.T, f *fixture) { setAllowUnknown(t, f.db, false) },
			build: func(*testing.T) *PluginBuild { return unknown.build() }, code: CodePublisherNotTrusted},
		{name: "unknown allowed when the setting is on (upgraded deployment)", setup: func(t *testing.T, f *fixture) { setAllowUnknown(t, f.db, true) },
			build: func(*testing.T) *PluginBuild { return unknown.build() }, status: PublisherUnknown},
		{name: "marketplace-listed key", source: "marketplace",
			build: func(*testing.T) *PluginBuild {
				b := listed.build()
				b.ListedPubkey = []byte(listed.file)
				return b
			}, status: PublisherMarketplace},
		{name: "a key the index lists for another build is not trusted",
			build: func(*testing.T) *PluginBuild {
				b := unknown.build()
				b.ListedPubkey = []byte(listed.file)
				return b
			}, code: CodePublisherNotTrusted},
		{name: "a listed key that was only seen", setup: func(t *testing.T, f *fixture) { listed.seen(t, f.db) },
			build: func(*testing.T) *PluginBuild { return listed.listedBuild() }, status: PublisherMarketplace},
		{name: "a listed key an admin does not trust", setup: func(t *testing.T, f *fixture) { listed.untrust(t, f.db) },
			build: func(*testing.T) *PluginBuild { return listed.listedBuild() }, code: CodePublisherNotTrusted},
		{name: "a built-in id with a trusted key", setup: func(t *testing.T, f *fixture) { trusted.trust(t, f.db) },
			build: func(*testing.T) *PluginBuild { return trusted.buildOf("com.platypus.sys-info") }, kind: apierror.CodeInvalidArgument},
		{name: "a built-in id with a listed key", source: "marketplace",
			build: func(*testing.T) *PluginBuild {
				b := listed.buildOf("com.platypus.sys-info")
				b.ListedPubkey = []byte(listed.file)
				return b
			}, kind: apierror.CodeInvalidArgument},
		{name: "a built-in id with unknown publishers allowed", setup: func(t *testing.T, f *fixture) { setAllowUnknown(t, f.db, true) },
			build: func(*testing.T) *PluginBuild { return unknown.buildOf("com.platypus.sys-info") }, kind: apierror.CodeInvalidArgument},
		{name: "a built-in id with the key of the server's own bundle", setup: func(t *testing.T, f *fixture) {
			trusted.trust(t, f.db)
			f.svc.bulk.SystemKey = []byte(trusted.file)
		}, build: func(*testing.T) *PluginBuild { return trusted.buildOf("com.platypus.sys-info") }, status: PublisherTrusted},
		{name: "a built-in id with the system key", source: "system",
			build: func(t *testing.T) *PluginBuild { return systemTestPublisher(t).buildOf("com.platypus.sys-info") }, status: PublisherSystem},
		{name: "system key skips the gate", source: "system",
			build: func(t *testing.T) *PluginBuild { return systemTestPublisher(t).build() }, status: PublisherSystem},
		{name: "system key id with another key", source: "system",
			build: func(t *testing.T) *PluginBuild { return systemTestPublisher(t).impostor().build() }, code: CodePublisherKeyConflict},
		{name: "same key id, different key than stored", setup: func(t *testing.T, f *fixture) { trusted.trust(t, f.db) },
			build: func(*testing.T) *PluginBuild { return trusted.impostor().build() }, code: CodePublisherKeyConflict},
		{name: "manifest names another key", setup: func(t *testing.T, f *fixture) { setAllowUnknown(t, f.db, true) },
			build: func(*testing.T) *PluginBuild {
				b := unknown.build()
				b.Manifest = trusted.manifest("com.example.trust", "1.0.0")
				return b
			}, kind: apierror.CodeInvalidArgument},
		{name: "not a public key",
			build: func(*testing.T) *PluginBuild {
				b := unknown.build()
				b.PublisherPubkey = []byte("nope")
				return b
			}, kind: apierror.CodeInvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, rec, pushed := publisherFixture(t)
			if tc.setup != nil {
				tc.setup(t, f)
			}
			b := tc.build(t)
			_, err := installBuild(f, b, tc.source)
			switch {
			case tc.code != "":
				if refusedCode(err) != tc.code {
					t.Fatalf("err = %v, want refusal %s", err, tc.code)
				}
			case tc.kind != "":
				if KindOf(err) != tc.kind {
					t.Fatalf("err = %v, want kind %v", err, tc.kind)
				}
			case err != nil:
				t.Fatalf("install: %v", err)
			}
			wantPushed := int32(0)
			if tc.status != "" {
				wantPushed = 1
			}
			if pushed.Load() != wantPushed {
				t.Fatalf("installs pushed = %d, want %d", pushed.Load(), wantPushed)
			}
			meta := auditMeta(t, f, rec, "plugin.install")
			if tc.status != "" && meta["publisher_status"] != tc.status {
				t.Errorf("publisher_status = %v, want %s (%v)", meta["publisher_status"], tc.status, meta)
			}
		})
	}
}

// A key seen for the first time is recorded, untrusted, with who sent
// it; the system key is never stored.
func TestInstallPluginRecordsFirstSight(t *testing.T) {
	f, rec, _ := publisherFixture(t)
	defer rec.Close()
	p := newTestPublisher()
	if _, err := installBuild(f, p.build(), "inline"); refusedCode(err) != CodePublisherNotTrusted {
		t.Fatalf("err = %v", err)
	}
	row, err := f.db.PluginPublishers().Get(context.Background(), p.id)
	if err != nil || row.Trusted || row.FirstSeenBy != "user:"+f.callers["admin"].UserID || row.Pubkey != pluginbundle.PublicKeyLine(p.pk) {
		t.Fatalf("first sight = %+v, %v", row, err)
	}
	if _, err := installBuild(f, systemTestPublisher(t).build(), "system"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.PluginPublishers().Get(context.Background(), pluginbundle.SystemPublisherKeyID()); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("system key stored: %v", err)
	}
}

// Every view of a listed key's status follows an admin's decision: the
// inspection of files, the installed plugins and updates, and the list of
// keys.
func TestPublisherStatusFollowsDecision(t *testing.T) {
	const id = "com.example.mkt"
	for name, tc := range map[string]struct {
		setup func(testPublisher, *testing.T, *storage.DB)
		want  string
	}{
		"never seen":  {func(testPublisher, *testing.T, *storage.DB) {}, PublisherMarketplace},
		"only seen":   {testPublisher.seen, PublisherMarketplace},
		"trusted":     {testPublisher.trust, PublisherTrusted},
		"not trusted": {testPublisher.untrust, PublisherUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			f, ctx, p := newFixture(t), context.Background(), newTestPublisher()
			tc.setup(p, t, f.db)
			if _, err := f.db.ExecContext(ctx, `
				INSERT INTO marketplace_plugin_versions
				  (plugin_id, version, name, latest_version, publisher_key_id, wasm_url, signature_url,
				   wasm_sha256_hex, fetched_at_unix, publisher_pubkey)
				VALUES (?, '1.0.0', 'm', '1.0.0', ?, 'w', 's', 'sha', 1, ?)`, id, p.id, []byte(p.file)); err != nil {
				t.Fatal(err)
			}
			f.svc = New(Deps{DB: f.db, Marketplace: fakeMarket{rows: []corepkg.PluginRow{{PluginID: id, Version: "1.0.0", PublisherPubkey: []byte(p.file)}}}})
			if got := f.svc.PublisherKeyStatus(ctx, []byte(p.file), id); got != tc.want {
				t.Errorf("inspected: %s, want %s", got, tc.want)
			}
			if got := (publisherStatuses{svc: f.svc, ctx: ctx, known: map[string]storage.PluginPublisher{}}).status(p.id, true); got != tc.want {
				t.Errorf("installed: %s, want %s", got, tc.want)
			}
			list, err := f.svc.ListPluginPublishers.Do(ctx, f.callers["global-admin"], &PluginPublishersRequest{})
			if err != nil || len(list.Publishers) != 2 {
				t.Fatalf("list = %+v, %v", list, err)
			}
			if v := list.Publishers[1]; v.Status != tc.want || !slices.Equal(v.MarketplacePlugins, []string{id}) {
				t.Errorf("listed: %+v, want %s", v, tc.want)
			}
		})
	}
}

// A bulk install signed by an untrusted key is refused once, as a
// whole: no agent gets the build.
func TestBulkInstallPluginUntrustedPublisher(t *testing.T) {
	f, rec, pushed := publisherFixture(t)
	p := newTestPublisher()
	_, err := f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], &BulkInstallPluginRequest{
		Project: "A", Agents: []string{f.hostA.AgentID, f.dbA.AgentID},
		Source:  "inline",
		Resolve: func(context.Context) (*PluginBuild, error) { return p.build(), nil },
	})
	if refusedCode(err) != CodePublisherNotTrusted {
		t.Fatalf("err = %v", err)
	}
	if pushed.Load() != 0 {
		t.Fatalf("%d installs pushed", pushed.Load())
	}
	if meta := auditMeta(t, f, rec, "plugin.install.bulk"); meta["publisher_key_id"] != p.id {
		t.Errorf("audit meta %v", meta)
	}
}

// A bulk install under a built-in id needs a key of the built-in plugins,
// when it is accepted and at each host's turn.
func TestBulkInstallPluginReservedID(t *testing.T) {
	f, rec, pushed := publisherFixture(t)
	defer rec.Close()
	p := newTestPublisher()
	p.trust(t, f.db)
	install := func() (*BulkInstallResult, error) {
		return f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], &BulkInstallPluginRequest{
			Project: "A", Agents: []string{f.hostA.AgentID, f.dbA.AgentID},
			Source:  "inline",
			Resolve: func(context.Context) (*PluginBuild, error) { return p.buildOf("com.platypus.sys-info"), nil },
		})
	}
	if _, err := install(); KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "reserved") || pushed.Load() != 0 {
		t.Fatalf("err = %v, %d installs pushed", err, pushed.Load())
	}
	f.svc.bulk.SystemKey = []byte(p.file)
	if _, err := install(); err != nil || pushed.Load() != 2 {
		t.Fatalf("with the bundle's key: %v, %d installs pushed, want 2", err, pushed.Load())
	}
}

// Listing an agent's plugins records the keys of what it runs, by id,
// untrusted, as seen by the agent; the plugins keep running.
func TestListPluginsRecordsInstalledKeys(t *testing.T) {
	f := newFixture(t)
	known := newTestPublisher()
	known.trust(t, f.db)
	links := fakePluginAgents(t, func(_ string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if req.GetList() == nil {
			return
		}
		_ = link.WriteFrame(stream, &v2pb.PluginMgmtResponse{Result: &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{
			Plugins: []*v2pb.PluginInfo{
				{Id: "a", PublisherKeyId: "aaaaaaaaaaaaaaaa"},
				{Id: "b", PublisherKeyId: "aaaaaaaaaaaaaaaa"},
				{Id: "c", Name: "Disk", Enabled: true, PublisherKeyId: known.id, Methods: []string{"report"}, Translations: map[string]*v2pb.PluginText{"zh": {Name: "磁盘"}}},
				{Id: "sys", PublisherKeyId: pluginbundle.SystemPublisherKeyID(), Methods: []string{"report"}},
			},
		}}})
	}, f.hostA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	out, err := f.svc.ListPlugins.Do(context.Background(), f.callers["admin"], &PluginsRequest{Project: "A", AgentID: f.hostA.AgentID})
	if err != nil || len(out.Plugins) != 4 {
		t.Fatalf("list: %v %+v", err, out)
	}
	if m := out.Plugins[2].Methods; len(m) != 1 || m[0] != "report" {
		t.Errorf("methods = %v", m)
	}
	// An operator may ask for a report, but not see the plugins: the one that is switched off is not offered.
	reports, err := f.svc.PluginReports.Do(context.Background(), f.callers["operator"], &PluginsRequest{Project: "A", AgentID: f.hostA.AgentID})
	if err != nil || !reflect.DeepEqual(reports.Plugins, []ReportingPlugin{{ID: "c", Name: "Disk", Translations: map[string]pluginbundle.ManifestText{"zh": {Name: "磁盘"}}}}) {
		t.Errorf("reports: %+v, %v", reports, err)
	}
	rows, err := f.db.PluginPublishers().List(context.Background())
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	byID := map[string]storage.PluginPublisher{rows[0].KeyID: rows[0], rows[1].KeyID: rows[1]}
	if r := byID["aaaaaaaaaaaaaaaa"]; r.Trusted || r.Pubkey != "" || r.FirstSeenBy != "agent:"+f.hostA.AgentID {
		t.Errorf("reported key = %+v", r)
	}
	if r := byID[known.id]; !r.Trusted || r.FirstSeenBy != "user:test" {
		t.Errorf("known key changed: %+v", r)
	}
}

// Managing the trust list needs admin:settings; trust and untrust are
// audited in the server category, and the list shows each key's
// status: system first, then by key id, marketplace keys included.
func TestPluginPublisherOperations(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	admin := f.callers["global-admin"]
	p, mkt := newTestPublisher(), newTestPublisher()

	for _, role := range []string{"admin", "operator", "viewer", "non-member"} {
		if _, err := f.svc.ListPluginPublishers.Do(ctx, f.callers[role], &PluginPublishersRequest{}); !Refused(err) {
			t.Errorf("%s list: %v, want refused", role, err)
		}
		if _, err := f.svc.TrustPluginPublisher.Do(ctx, f.callers[role], &TrustPluginPublisherRequest{KeyID: p.id, Pubkey: p.file}); !Refused(err) {
			t.Errorf("%s trust: %v, want refused", role, err)
		}
		if _, err := f.svc.UntrustPluginPublisher.Do(ctx, f.callers[role], &UntrustPluginPublisherRequest{KeyID: p.id}); !Refused(err) {
			t.Errorf("%s untrust: %v, want refused", role, err)
		}
	}

	// Bad requests.
	for name, req := range map[string]*TrustPluginPublisherRequest{
		"not a key":  {KeyID: p.id, Pubkey: "nope"},
		"wrong id":   {KeyID: mkt.id, Pubkey: p.file},
		"system key": {KeyID: pluginbundle.SystemPublisherKeyID(), Pubkey: pluginbundle.SystemPublisherKey},
	} {
		if _, err := f.svc.TrustPluginPublisher.Do(ctx, admin, req); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v, want invalid argument", name, err)
		}
	}
	// The key line alone is accepted; the id is matched case-insensitively.
	line := pluginbundle.PublicKeyLine(p.pk)
	v, err := f.svc.TrustPluginPublisher.Do(ctx, admin, &TrustPluginPublisherRequest{KeyID: strings.ToUpper(p.id), Pubkey: line, Name: "Acme"})
	if err != nil || v.Status != PublisherTrusted || v.Name != "Acme" || v.Pubkey != line || v.DecidedBy != "user:"+admin.UserID {
		t.Fatalf("trust: %+v, %v", v, err)
	}
	if _, err := f.svc.TrustPluginPublisher.Do(ctx, admin, &TrustPluginPublisherRequest{KeyID: p.id, Pubkey: p.impostor().file}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("impostor key: %v, want conflict", err)
	}

	// A marketplace listing, and a key an agent reported.
	if _, err := f.db.ExecContext(ctx, `
		INSERT INTO marketplace_plugin_versions
		  (plugin_id, version, name, latest_version, publisher_key_id, wasm_url, signature_url,
		   wasm_sha256_hex, fetched_at_unix, publisher_pubkey)
		VALUES ('com.example.mkt', '1.0.0', 'm', '1.0.0', ?, 'w', 's', 'sha', 1, ?)`, mkt.id, []byte(mkt.file)); err != nil {
		t.Fatal(err)
	}
	recordSeenPublishers(ctx, f.db, "agent:ag-x", []string{"0000000000000001"})

	list, err := f.svc.ListPluginPublishers.Do(ctx, admin, &PluginPublishersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]PluginPublisherView{}
	for _, v := range list.Publishers {
		got[v.KeyID] = v
	}
	if len(list.Publishers) != 4 || list.Publishers[0].Status != PublisherSystem || list.Publishers[0].KeyID != pluginbundle.SystemPublisherKeyID() {
		t.Fatalf("list = %+v", list.Publishers)
	}
	if got[p.id].Status != PublisherTrusted || got[mkt.id].Status != PublisherMarketplace ||
		len(got[mkt.id].MarketplacePlugins) != 1 || got["0000000000000001"].Status != PublisherUnknown {
		t.Fatalf("statuses = %+v", got)
	}
	for i := 2; i < len(list.Publishers); i++ {
		if list.Publishers[i-1].KeyID > list.Publishers[i].KeyID {
			t.Errorf("not ordered by key id: %+v", list.Publishers)
		}
	}
	// Paged one key at a time, the pages are the whole list in order.
	var paged []PluginPublisherView
	cursor := ""
	for range 10 {
		pg, err := f.svc.ListPluginPublishers.Do(ctx, admin, &PluginPublishersRequest{Limit: "1", Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		paged = append(paged, pg.Publishers...)
		if cursor = pg.NextCursor; cursor == "" {
			break
		}
	}
	if !slices.EqualFunc(paged, list.Publishers, func(a, b PluginPublisherView) bool { return a.KeyID == b.KeyID }) {
		t.Errorf("paged = %+v, want %+v", paged, list.Publishers)
	}
	if _, err := f.svc.ListPluginPublishers.Do(ctx, admin, &PluginPublishersRequest{Cursor: "!"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("bad cursor: %v", err)
	}

	if _, err := f.svc.UntrustPluginPublisher.Do(ctx, admin, &UntrustPluginPublisherRequest{KeyID: p.id}); err != nil {
		t.Fatal(err)
	}
	if row, _ := f.db.PluginPublishers().Get(ctx, p.id); row.Trusted {
		t.Errorf("still trusted: %+v", row)
	}
	if _, err := f.svc.UntrustPluginPublisher.Do(ctx, admin, &UntrustPluginPublisherRequest{KeyID: "ffffffffffffffff"}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("untrust unknown: %v, want not found", err)
	}

	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"plugin.publisher.trust", "plugin.publisher.untrust"}})
	if err != nil {
		t.Fatal(err)
	}
	ok := 0
	for _, r := range rows {
		if r.Category == storage.CategoryServer && r.TargetID == p.id && r.Outcome == "success" {
			ok++
		}
	}
	if ok != 2 {
		t.Errorf("successful trust/untrust rows = %d, want 2: %+v", ok, rows)
	}
}

// The server verifies a build itself, before any agent gets it:
// agents built before that do not compare the manifest.
func TestInstallVerifiesPackage(t *testing.T) {
	p := newTestPublisher()
	const id = "com.example.trust"
	change := func(from, to string) func(*PluginBuild) {
		return func(b *PluginBuild) { b.Manifest = []byte(strings.Replace(string(b.Manifest), from, to, 1)) }
	}
	cases := map[string]struct {
		change func(*PluginBuild)
		want   string // in the error; empty: installed
	}{
		"as signed":         {change: func(*PluginBuild) {}},
		"new permission":    {change("resources:", "capabilities:\n  sysinfo: true\nresources:"), "another plugin.yaml"},
		"new version":       {func(b *PluginBuild) { change("version: 1.0.0", "version: 9.0.0")(b); b.Version = "9.0.0" }, "another plugin.yaml"},
		"offered as newer":  {func(b *PluginBuild) { b.Version = "9.0.0" }, "plugin.yaml is com.example.trust@1.0.0, not com.example.trust@9.0.0"},
		"offered as other":  {func(b *PluginBuild) { b.PluginID = "com.example.other" }, "not com.example.other@1.0.0"},
		"other wasm":        {func(b *PluginBuild) { b.Wasm = []byte("x") }, "does not match the wasm"},
		"not a signature":   {func(b *PluginBuild) { b.Signature = []byte("s") }, "not a minisign signature"},
		"signature removed": {func(b *PluginBuild) { b.Signature = nil }, "not a minisign signature"},
		"hash removed": {func(b *PluginBuild) {
			lines := strings.Split(string(b.Signature), "\n")
			lines[2] = "trusted comment: " + id + "@1.0.0"
			b.Signature = []byte(strings.Join(lines, "\n"))
		}, "does not match the wasm"},
		"signed the old way": {func(b *PluginBuild) {
			sig, err := pluginbundle.Sign(p.sk, b.Wasm, id+"@1.0.0")
			if err != nil {
				t.Fatal(err)
			}
			b.Signature = []byte(pluginbundle.EncodeSignature(sig))
		}, "does not cover plugin.yaml"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, rec, pushed := publisherFixture(t)
			defer rec.Close()
			p.trust(t, f.db)
			b := p.build()
			tc.change(b)
			_, err := installBuild(f, b, "inline")
			if tc.want == "" {
				if err != nil || pushed.Load() != 1 {
					t.Fatalf("err = %v, pushed %d", err, pushed.Load())
				}
				return
			}
			kind := apierror.CodeInvalidArgument
			if name == "signed the old way" {
				kind = apierror.CodeManifestNotSigned
			}
			if KindOf(err) != kind || !strings.Contains(err.Error(), tc.want) || pushed.Load() != 0 {
				t.Fatalf("err = %v (pushed %d), want %q", err, pushed.Load(), tc.want)
			}
		})
	}
}

// The server refuses a name that shows as something else before any host gets
// the plugin.
func TestBulkInstallPluginMisleadingName(t *testing.T) {
	f, rec, pushed := publisherFixture(t)
	defer rec.Close()
	p := newTestPublisher()
	p.trust(t, f.db)
	b := p.build()
	b.Manifest = append(b.Manifest, "\ndescription: \"a\\u202Eb\"\n"...)
	_, err := f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], &BulkInstallPluginRequest{
		Project: "A", Agents: []string{f.hostA.AgentID}, Source: "inline",
		Resolve: func(context.Context) (*PluginBuild, error) { return b, nil },
	})
	if KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "description has invisible") || pushed.Load() != 0 {
		t.Fatalf("err = %v, %d installs pushed", err, pushed.Load())
	}
}
