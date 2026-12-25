package operations

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const testServerKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestJoinKeys(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	core.SetInstallTrust(core.InstallTrust{ServerKey: func(context.Context) (string, error) { return testServerKey, nil }})
	t.Cleanup(func() { core.SetInstallTrust(core.InstallTrust{}) })
	reg := settings.New(f.db, nil)
	f.svc = New(Deps{DB: f.db, Links: newLinks(), Settings: reg})
	f.svc.relays.every = time.Hour // it does not wait for the next look
	activity.SetRecorder(activity.New(f.db))
	t.Cleanup(func() { activity.SetRecorder(nil) })
	rest := New(Deps{
		DB: f.db, Settings: reg, Enrollment: enrollment.New(f.db),
		AgentHostAllowed: func(h string) bool { return h == "p.example" },
	})
	set := func(who string, on *bool) error {
		_, err := rest.SetJoinPolicy.Do(ctx, f.callers[who], &SetJoinPolicyRequest{Project: "A", Enabled: on})
		return err
	}
	create := func(who string, change func(*CreateJoinKeyRequest)) (*CreatedJoinKey, error) {
		req := &CreateJoinKeyRequest{Project: "A", ServerEndpoint: "p.example:9443", IncludeServer: true}
		if change != nil {
			change(req)
		}
		return rest.CreateJoinKey.Do(ctx, f.callers[who], req)
	}
	yes := true

	if _, err := create("admin", nil); KindOf(err) != apierror.CodeConflict {
		t.Errorf("made while it is off: %v", err)
	}
	if err := set("operator", &yes); !Refused(err) {
		t.Errorf("an operator switched it on: %v", err)
	}
	if set("admin", nil) == nil {
		t.Error("no switch was taken")
	}
	if err := set("admin", &yes); err != nil {
		t.Fatal(err)
	}
	if _, err := create("viewer", nil); !Refused(err) {
		t.Errorf("a viewer made a key: %v", err)
	}

	for name, change := range map[string]func(*CreateJoinKeyRequest){
		"no server":         func(r *CreateJoinKeyRequest) { r.ServerEndpoint = "" },
		"another server":    func(r *CreateJoinKeyRequest) { r.ServerEndpoint = "other.example:9443" },
		"too long":          func(r *CreateJoinKeyRequest) { r.TTLSeconds = int(joinMaxTTL/time.Second) + 1 },
		"too short":         func(r *CreateJoinKeyRequest) { r.TTLSeconds = 5 },
		"too many hosts":    func(r *CreateJoinKeyRequest) { r.MaxUses = joinMaxUses + 1 },
		"an end and none":   func(r *CreateJoinKeyRequest) { r.TTLSeconds, r.NoEnd = 3600, true },
		"a limit and none":  func(r *CreateJoinKeyRequest) { r.MaxUses, r.NoLimit = 5, true },
		"a negative number": func(r *CreateJoinKeyRequest) { r.MaxUses = -1 },
		"no network":        func(r *CreateJoinKeyRequest) { r.Networks = []string{"office"} },
		"no address":        func(r *CreateJoinKeyRequest) { r.Hosts = []string{"10.0.0.1:x"} },
		"many addresses":    func(r *CreateJoinKeyRequest) { r.Hosts = make([]string, joinkey.MostAddrs+1) },
		"a tag twice":       func(r *CreateJoinKeyRequest) { r.Tags = []JoinKeyTag{{Key: "a"}, {Key: "a", Value: "b"}} },
		"a wrong tag":       func(r *CreateJoinKeyRequest) { r.Tags = []JoinKeyTag{{Key: "a b"}} },
		"a long text":       func(r *CreateJoinKeyRequest) { r.Description = strings.Repeat("x", MaxName+1) },
	} {
		if _, err := create("admin", change); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	noServer := func(r *CreateJoinKeyRequest) { r.IncludeServer = false }
	if _, err := create("admin", noServer); KindOf(err) != apierror.CodeConflict {
		t.Errorf("a key for which nobody would answer: %v", err)
	}

	made, err := create("admin", func(r *CreateJoinKeyRequest) {
		r.Hosts, r.Networks = []string{"10.0.0.5"}, []string{"10.1.2.3/8", "192.0.2.7"}
		r.Tags = []JoinKeyTag{{Key: "env", Value: "prod"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	k, err := joinkey.Parse(made.Text)
	if err != nil {
		t.Fatal(err)
	}
	if k.Server != "p.example:9443" || !slices.Equal(k.Addrs, []string{"10.0.0.5:7420"}) || string(k.Door()) != string(made.Key.Door) {
		t.Errorf("in the key: %+v", k)
	}
	if !slices.Equal(made.Key.Networks, []string{"10.0.0.0/8", "192.0.2.7/32"}) || *made.Key.MaxUses != joinDefaultUses || time.Until(*made.Key.ExpiresAt).Round(time.Hour) != joinDefaultTTL {
		t.Errorf("made: %+v %+v", made.Key.EnrollmentToken, made.Key.JoinKey)
	}

	// Hosts that carry others are told what to answer to, and when it ends.
	web := linkedAs(t, f.svc, "ag-web-a", &link.HelloRelay{Addrs: []string{"10.0.0.1:7420"}})
	awaitList(t, web, "that it is off", func(h *v2pb.RelayHosts) bool { return !h.GetOn() && len(h.GetDoors()) == 0 })
	if err := reg.Set(ctx, settings.KeyRelayEnabled, "true", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := rest.SetRelayPolicy.Do(ctx, f.callers["admin"], &SetRelayPolicyRequest{Project: "A", Enabled: &yes}); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "of the key", func(h *v2pb.RelayHosts) bool {
		return len(h.GetDoors()) == 1 && string(h.GetDoors()[0].GetDoor()) == string(made.Key.Door) && h.GetDoors()[0].GetSecondsLeft() > 0
	})
	endless, err := create("admin", func(r *CreateJoinKeyRequest) { r.IncludeServer, r.NoEnd, r.NoLimit = false, true, true })
	if err != nil {
		t.Fatalf("a key to search with: %v", err)
	}
	if endless.Key.ExpiresAt != nil || endless.Key.MaxUses != nil {
		t.Errorf("without end and limit: %+v", endless.Key.EnrollmentToken)
	}
	awaitList(t, web, "of the key without an end", func(h *v2pb.RelayHosts) bool {
		return slices.ContainsFunc(h.GetDoors(), func(d *v2pb.RelayDoor) bool {
			return string(d.GetDoor()) == string(endless.Key.Door) && d.GetSecondsLeft() > 365*24*3600
		})
	})
	revoke := func(who, project string) error {
		_, err := rest.RevokeJoinKey.Do(ctx, f.callers[who], &JoinKeyRequest{Project: project, KeyID: made.Key.TokenID})
		return err
	}
	if err := revoke("viewer", "A"); !Refused(err) {
		t.Errorf("a viewer revoked a key: %v", err)
	}
	if err := revoke("global-admin", "B"); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("revoked in another project: %v", err)
	}
	if err := revoke("admin", "A"); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "that a key is revoked", func(h *v2pb.RelayHosts) bool { return len(h.GetDoors()) == 1 })
	no := false
	if err := set("admin", &no); err != nil {
		t.Fatal(err)
	}
	awaitList(t, web, "that it is off again", func(h *v2pb.RelayHosts) bool { return h.GetOn() && len(h.GetDoors()) == 0 })

	list, err := rest.ListJoinKeys.Do(ctx, f.callers["admin"], &ListJoinKeysRequest{Project: "A"})
	if err != nil || len(list.Keys) != 1 || list.Keys[0].TokenID != endless.Key.TokenID {
		t.Errorf("the good keys: %+v, %v", list, err)
	}
	list, err = rest.ListJoinKeys.Do(ctx, f.callers["admin"], &ListJoinKeysRequest{Project: "A", IncludeInactive: true})
	if err != nil || len(list.Keys) != 2 {
		t.Errorf("all keys: %+v, %v", list, err)
	}
	// Another token is no join key, and a join key shows no secret in the log.
	tok, err := rest.IssueEnrollmentToken.Do(ctx, f.callers["admin"], &IssueEnrollmentTokenRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rest.RevokeJoinKey.Do(ctx, f.callers["admin"], &JoinKeyRequest{Project: "A", KeyID: tok.TokenID}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("another token revoked as a join key: %v", err)
	}
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"join_key.create"}})
	if err != nil || len(rows) == 0 {
		t.Fatalf("log: %v, %v", rows, err)
	}
	for _, r := range rows {
		if strings.Contains(r.Meta, k.Token) || strings.Contains(r.Meta, joinkey.Prefix) {
			t.Errorf("the log has the key: %s", r.Meta)
		}
	}
}

// A tag that decides which hosts a member sees is not for everybody who may
// enroll hosts, also when it gets that meaning after the key was made.
func TestJoinKeys_Tags(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	limit := func(tag string) {
		t.Helper()
		if _, err := f.db.ExecContext(ctx, `UPDATE project_members SET host_tags = ? WHERE user_id = 'u-a-viewer'`, tag); err != nil {
			t.Fatal(err)
		}
	}
	tags := [][2]string{{"role", "web"}, {"env", "prod"}}
	give := func(writes bool, host string) []string {
		t.Helper()
		red := &enrollment.RedeemResult{TokenID: "plt_x", ProjectID: "A", Join: &storage.JoinKey{Tags: tags, WritesTags: writes}}
		setJoinTags(ctx, f.db, red, host)
		have, err := f.db.HostAnnotations().Tags(ctx, host)
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, tag := range have {
			keys = append(keys, tag.Key)
		}
		slices.Sort(keys)
		return keys
	}
	limit(`["role=web"]`)
	if got := give(false, f.hostA.ID); !slices.Equal(got, []string{"env"}) {
		t.Errorf("tags of a key made without projects:settings: %v", got)
	}
	if got := give(true, f.dbA.ID); !slices.Equal(got, []string{"env", "role"}) {
		t.Errorf("tags of a key made with projects:settings: %v", got)
	}
}

// A join key follows the addresses of the server as an install command does,
// and who joins with an old one is told the current one.
func TestJoinKeys_Addresses(t *testing.T) {
	f, ctx := newFixture(t), t.Context()
	core.SetInstallTrust(core.InstallTrust{ServerKey: func(context.Context) (string, error) { return testServerKey, nil }})
	t.Cleanup(func() { core.SetInstallTrust(core.InstallTrust{}) })
	reg := settings.New(f.db, &config.Options{ExternalAddr: "now.test:443"})
	f.svc = New(Deps{DB: f.db, Settings: reg, Enrollment: enrollment.New(f.db), AgentHostAllowed: func(host string) bool {
		return host == "inside" || slices.ContainsFunc(reg.Addresses(ctx), func(a string) bool { return link.NormalizeHost(a) == host })
	}})
	if err := f.db.Projects().SetJoinEnabled(ctx, "A", true); err != nil {
		t.Fatal(err)
	}
	create := func(caller, addr string) error {
		_, err := f.svc.CreateJoinKey.Do(ctx, f.callers[caller], &CreateJoinKeyRequest{Project: "A", ServerEndpoint: addr, IncludeServer: true})
		return err
	}
	if err := create("admin", "new.test:443"); KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "admin:settings") {
		t.Errorf("a new address from an administrator of the project: %v", err)
	}
	for addr, want := range map[string]string{"new.test:443": "now.test:443", "now.test:443": "now.test:443", "inside:9443": "inside:9443"} {
		if got := f.svc.AddressNow(ctx, addr); got != want {
			t.Errorf("who joins with %s is told %s, want %s", addr, got, want)
		}
	}
	if err := create("global-admin", "new.test:443"); err != nil {
		t.Fatal(err)
	}
	if got := f.svc.AddressNow(ctx, "new.test:443"); got != "new.test:443" {
		t.Errorf("remembered, but who joins is told %s", got)
	}
}
