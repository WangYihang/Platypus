package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	mailer       = "com.example.mailer"
	mailerSchema = `{ type: object, required: [url], additionalProperties: false, properties: {
    url: { type: string }, password: { type: string, minLength: 6 }, port: { type: integer } } }`
)

// settingsFixture is a host with a real plugin manager and a plugin that shows
// the settings that it has.
type settingsFixture struct {
	*fixture
	t     *testing.T
	reg   atomic.Pointer[plugin.Registry] // a delivery can run while the agent starts again
	paths plugin.Paths
	key   pluginbundle.SecretKey
	pub   []byte
	keyID string
	admin *Caller
	// between runs once, after the plugins were listed and before the agent
	// takes the settings.
	between atomic.Pointer[func()]
}

func newSettingsFixture(t *testing.T) *settingsFixture {
	t.Helper()
	t.Setenv(cryptobox.EnvVar, strings.Repeat("0123456789abcdef", 4))
	f := &settingsFixture{fixture: newFixtureOn(t, storagetest.OpenDB(t)), t: t, paths: plugin.NewPaths(t.TempDir())}
	f.admin = f.callers["admin"]
	f.newKey()
	f.startAgent()
	f.svc = New(Deps{DB: f.db, Links: fakePluginAgents(t, func(_ string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if do := f.between.Load(); do != nil && req.GetConfigure() != nil && f.between.CompareAndSwap(do, nil) {
			(*do)()
		}
		_ = f.reg.Load().HandleMgmt(context.Background(), stream, req)
	}, f.hostA.AgentID)})
	f.install("1.0.0", mailerSchema, "a.example")
	return f
}

func (f *settingsFixture) newKey() {
	f.t.Helper()
	key, pk, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		f.t.Fatal(err)
	}
	f.key, f.pub, f.keyID = key, []byte(pluginbundle.EncodePublicKey(pk, "")), pluginbundle.HumanKeyID(pk)
}

// startAgent starts the plugin manager from its files, as after a restart.
func (f *settingsFixture) startAgent() {
	f.t.Helper()
	if old := f.reg.Load(); old != nil {
		old.Close(context.Background())
	}
	reg, err := plugin.New(plugin.Options{Paths: f.paths})
	if err != nil {
		f.t.Fatal(err)
	}
	reg.Load(f.t.Context())
	f.reg.Store(reg)
	f.t.Cleanup(func() { reg.Close(context.Background()) })
}

// install installs a version of the plugin that may reach host.
func (f *settingsFixture) install(version, schema, host string) {
	f.t.Helper()
	manifest := []byte(`
api_version: 1
id: ` + mailer + `
name: Mailer
version: ` + version + `
author: { name: Test, email: test@example.com }
license: Apache-2.0
runtime: { type: wasm, entry: mailer.wasm, abi: extism/1 }
rpc:
  - { name: show, request: { proto: Empty }, response: { proto: Empty } }
capabilities:
  net.http: { hosts: ["` + host + `"] }
resources: { max_memory_mb: 16, max_invocation_ms: 5000 }
config:
  schema_version: 1
  schema: ` + schema + `
  secret_fields: [/password]
signature: { algo: minisign-ed25519, key_id: ` + f.keyID + `, sig_file: mailer.wasm.minisig }
`)
	wasm := wasmtest.SettingsReader()
	sig, err := pluginbundle.SignPackage(f.key, manifest, wasm)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.reg.Load().InstallFromBytes(f.t.Context(), plugin.InstallParams{
		PluginID: mailer, Version: version, PublisherPubkey: f.pub, Manifest: manifest, Wasm: wasm, Signature: sig,
		GrantedCapabilities: []pluginbundle.CapabilityID{pluginbundle.CapNetHTTP},
	}, nil); err != nil {
		f.t.Fatal(err)
	}
}

func (f *settingsFixture) shown() string {
	f.t.Helper()
	resp := f.reg.Load().Invoke(f.t.Context(), &v2pb.PluginCallRequest{PluginId: mailer, Method: "show"})
	if resp.GetError() != "" {
		f.t.Fatal(resp.GetError())
	}
	return string(resp.GetPayload())
}

// shows waits until the plugin has these settings.
func (f *settingsFixture) shows(what, want string) {
	f.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got := f.shown()
		if got == want {
			return
		}
		if time.Now().After(end) {
			f.t.Fatalf("%s: the plugin has %q; want %q", what, got, want)
		}
	}
}

func (f *settingsFixture) target() HostTarget {
	return HostTarget{Project: "A", AgentID: f.hostA.AgentID}
}

// digest is of the plugin as it is shown now.
func (f *settingsFixture) digest() string {
	f.t.Helper()
	got, err := f.svc.GetPluginSettings.Do(f.t.Context(), f.admin, &PluginSettingsRequest{HostTarget: f.target(), PluginID: mailer})
	if err != nil {
		f.t.Fatal(err)
	}
	return got.Digest
}

func (f *settingsFixture) save(c *Caller, digest, settings string) (*PluginSettings, error) {
	f.t.Helper()
	req := &SavePluginSettingsRequest{HostTarget: f.target(), PluginID: mailer, Digest: digest}
	if err := json.Unmarshal([]byte(settings), &req.Settings); err != nil {
		f.t.Fatal(err)
	}
	return f.svc.SavePluginSettings.Do(f.t.Context(), c, req)
}

func (f *settingsFixture) mustSave(settings string) *PluginSettings {
	f.t.Helper()
	out, err := f.save(f.admin, f.digest(), settings)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *settingsFixture) need(want string) {
	f.t.Helper()
	got, err := f.svc.GetPluginSettings.Do(f.t.Context(), f.admin, &PluginSettingsRequest{HostTarget: f.target(), PluginID: mailer})
	if err != nil || got.Need != want {
		f.t.Errorf("need = %+v, %v; want %q", got, err, want)
	}
	list, err := f.svc.ListPlugins.Do(f.t.Context(), f.admin, &PluginsRequest{HostTarget: f.target()})
	if err != nil || len(list.Plugins) != 1 || list.Plugins[0].SettingsNeed != want || !list.Plugins[0].TakesSettings {
		f.t.Errorf("list_plugins = %+v, %v; want the need %q", list, err, want)
	}
}

func (f *settingsFixture) secret(project, name, value string) string {
	f.t.Helper()
	return f.secretIn(f.t.Context(), project, name, value)
}

// newSecret is a secret that no plugin has yet. It waits until the server has
// looked for these, which would else find what the test does next.
func (f *settingsFixture) newSecret(project, name, value string) string {
	f.t.Helper()
	server := drain.New()
	id := f.secretIn(drain.WithState(f.t.Context(), server), project, name, value)
	server.Shutdown(f.t.Context(), drain.Plan{})
	return id
}

func (f *settingsFixture) secretIn(ctx context.Context, project, name, value string) string {
	f.t.Helper()
	s, err := f.svc.CreateSecret.Do(ctx, f.callers["global-admin"], &CreateSecretRequest{Project: project, Name: name, Value: value})
	if err != nil {
		f.t.Fatal(err)
	}
	return s.Secret.SecretID
}

func (f *settingsFixture) revoke(id string) {
	f.t.Helper()
	if _, err := f.svc.RevokeSecret.Do(f.t.Context(), f.admin, &RevokeSecretRequest{Project: "A", SecretID: id}); err != nil {
		f.t.Fatal(err)
	}
}

func withPassword(id string) string { return `{"url":"u","password":{"$secret":"` + id + `"}}` }

func resolvedTo(value string) string { return `{"password":"` + value + `","url":"u"}` }

// A plugin gets the secret that was chosen for it, and what happens to the
// secret, the agent and the plugin afterwards decides whether it keeps it.
func TestPluginSettingsFollowTheSecret(t *testing.T) {
	f := newSettingsFixture(t)
	var logged bytes.Buffer
	before := log.L
	log.L = slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer func() { log.L = before }()

	id := f.newSecret("A", "mail", "value-one")
	out := f.mustSave(withPassword(id))
	f.shows("saved", resolvedTo("value-one"))
	if out.NotSent != "" || out.Need != "" || !strings.Contains(string(out.Settings), id) || strings.Contains(string(out.Settings), "value-one") {
		t.Errorf("save answers %+v (%s)", out, out.Settings)
	}

	f.startAgent()
	f.shows("the agent started again", "")
	f.svc.giveAgentSettings(t.Context(), f.hostA.AgentID)
	f.shows("connected", resolvedTo("value-one"))

	f.revoke(id)
	f.shows("revoked", "")
	f.need(settingsSecretGone)
	f.secret("A", "mail", "value-two")
	f.shows("created anew", resolvedTo("value-two"))
	f.need("")

	f.install("1.1.0", mailerSchema, "a.example")
	f.svc.givePluginSettings(t.Context(), f.hostA)
	f.shows("the same with a new version", resolvedTo("value-two"))
	f.install("1.2.0", mailerSchema, "b.example")
	f.svc.givePluginSettings(t.Context(), f.hostA)
	f.shows("another address", "")
	f.need(settingsPluginChanged)
	f.mustSave(withPassword(id))
	f.shows("chosen again", resolvedTo("value-two"))
	f.need("")
	f.install("1.3.0", `{ type: object, properties: { url: { type: integer } } }`, "b.example")
	f.svc.givePluginSettings(t.Context(), f.hostA)
	f.shows("another schema", "")
	f.need(settingsPluginChanged)
	f.newKey()
	f.install("1.4.0", mailerSchema, "b.example")
	f.svc.givePluginSettings(t.Context(), f.hostA)
	f.shows("another publisher", "")
	f.mustSave(withPassword(id))
	f.shows("chosen for the new publisher", resolvedTo("value-two"))

	f.mustSave(`{}`)
	f.shows("taken away", "")
	f.need("")
	f.mustSave(withPassword(id))
	if _, err := f.svc.UninstallPlugin.Do(t.Context(), f.admin, &UninstallPluginRequest{HostTarget: f.target(), PluginID: mailer}); err != nil {
		t.Fatal(err)
	}
	f.install("1.4.0", mailerSchema, "b.example")
	f.svc.givePluginSettings(t.Context(), f.hostA)
	f.shows("installed again", "")
	if strings.Contains(logged.String(), "value-one") || strings.Contains(logged.String(), "value-two") {
		t.Errorf("the log has the secret:\n%s", logged.String())
	}
}

// What cannot be saved, and that the answer never has a value of a secret.
func TestPluginSettingsRefused(t *testing.T) {
	f := newSettingsFixture(t)
	id, elsewhere := f.newSecret("A", "mail", "value-one"), f.secret("B", "mail", "value-two")
	short, revoked := f.secret("A", "short", "12345"), f.secret("A", "old", "value-old")
	f.revoke(revoked)

	// They may manage plugins, but not choose secrets.
	now := time.Now().UTC()
	if err := f.db.Roles().Create(t.Context(), &storage.Role{Slug: "plugins", Name: "plugins", IsProject: true, CreatedAt: now, UpdatedAt: now},
		[]string{"hosts:read", "plugins:read", "plugins:manage"}); err != nil {
		t.Fatal(err)
	}
	manager := f.callers["non-member"]
	if err := f.db.Projects().AddMember(t.Context(), "A", manager.UserID, user.Role("plugins")); err != nil {
		t.Fatal(err)
	}

	shown := f.digest()
	for _, tc := range []struct {
		name, digest, settings string
		caller                 *Caller
		code                   apierror.Code
		says                   string
	}{
		{"who may not choose secrets", shown, withPassword(id), manager, apierror.CodeForbidden, "projects:secrets"},
		{"a reference anywhere", shown, `{"url":{"$secret":"x"}}`, manager, apierror.CodeForbidden, "projects:secrets"},
		{"who may only look", shown, `{"url":"u"}`, f.callers["viewer"], apierror.CodeForbidden, "plugins:manage"},
		{"a value", shown, `{"url":"u","password":"typed-in"}`, f.admin, apierror.CodeInvalidArgument, "/password takes a secret"},
		{"a secret of another project", shown, withPassword(elsewhere), f.admin, apierror.CodeInvalidArgument, "no such secret"},
		{"a revoked one", shown, withPassword(revoked), f.admin, apierror.CodeInvalidArgument, "no such secret"},
		{"a secret in another setting", shown, `{"url":{"$secret":"` + id + `"}}`, f.admin, apierror.CodeInvalidArgument, "takes none"},
		{"a secret that does not fit", shown, withPassword(short), f.admin, apierror.CodeInvalidArgument, "/password: the value of the secret does not fit"},
		{"a wrong type", shown, `{"url":"u","port":"x"}`, f.admin, apierror.CodeInvalidArgument, "/port: expected integer"},
		{"another digest", "0", `{"url":"u"}`, f.admin, apierror.CodeChangedMeanwhile, "look again"},
	} {
		_, err := f.save(tc.caller, tc.digest, tc.settings)
		said := ""
		if err != nil {
			said = err.Error()
		}
		if d, ok := errors.AsType[*authz.Denied](err); ok {
			said = string(d.Permission)
		}
		if code := KindOf(err); code != tc.code || !strings.Contains(said, tc.says) || strings.Contains(said, "12345") {
			t.Errorf("%s: %v (%s); want %s with %q", tc.name, err, code, tc.code, tc.says)
		}
	}
	f.shows("after all of these", "")
	if out, err := f.save(manager, shown, `{"url":"u","port":25}`); err != nil || out.NotSent != "" {
		t.Errorf("settings without a secret: %+v, %v", out, err)
	}
	f.shows("without a secret", `{"port":25,"url":"u"}`)
	f.mustSave(withPassword(id))
	if _, err := f.save(manager, shown, `{}`); err != nil {
		t.Errorf("taking a secret away: %v", err)
	}
	f.shows("taken away", "")

	specs := []storage.PluginSpec{{PluginID: mailer, ConfigOverrides: json.RawMessage(withPassword(id))}}
	if err := validPreset(&PresetFields{Name: "x", PluginSpecs: specs}, &storage.EnrollmentPreset{}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("a preset with a secret: %v", err)
	}
}

// A secret is chosen for the plugin that was shown. What came in its place
// meanwhile gets none, also with the same version.
func TestPluginSettingsAreForWhatWasShown(t *testing.T) {
	f := newSettingsFixture(t)
	id := f.newSecret("A", "mail", "value-one")
	for _, tc := range []struct {
		name    string
		replace func()
	}{
		{"another address", func() { f.install("1.0.0", mailerSchema, "b.example") }},
		{"another publisher", func() { f.newKey(); f.install("1.0.0", mailerSchema, "b.example") }},
		{"another version", func() { f.install("1.0.1", mailerSchema, "b.example") }},
	} {
		shown := f.digest()
		if again := f.digest(); again != shown {
			t.Fatalf("the digest of the same plugin is %s and %s", shown, again)
		}
		tc.replace()
		if _, err := f.save(f.admin, shown, withPassword(id)); KindOf(err) != apierror.CodeChangedMeanwhile {
			t.Errorf("%s: %v", tc.name, err)
		}
		f.shows(tc.name, "")
	}
	f.mustSave(withPassword(id))
	f.shows("looked again", resolvedTo("value-one"))

	// On the way to the agent: the server lists the plugin again and finds that
	// it may do more now.
	wider := func() { f.install("1.0.1", mailerSchema, "c.example") }
	f.between.Store(&wider)
	f.svc.givePluginSettings(t.Context(), f.hostA)
	if f.between.Load() != nil {
		t.Fatal("nothing was sent")
	}
	f.shows("replaced on the way", "")
	f.need(settingsPluginChanged)
	// The same again is no reason to withhold them.
	f.mustSave(withPassword(id))
	same := func() { f.install("1.0.2", mailerSchema, "c.example") }
	f.between.Store(&same)
	f.svc.givePluginSettings(t.Context(), f.hostA)
	f.shows("updated on the way", resolvedTo("value-one"))
}
