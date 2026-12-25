package operations

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// Files go directly only with the switches of the server and the project, and
// an agent that can do it.
func TestDirectPolicy(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	reg := settings.New(f.db, nil)
	f.svc = New(Deps{DB: f.db, Settings: reg})
	host := *f.hostA
	allowed := func(what string, want bool) {
		t.Helper()
		if err := NewDirectFiles(f.db, reg).Allowed(ctx, &host); (err == nil) != want {
			t.Errorf("%s: %v", what, err)
		}
	}
	set := func(who string, on *bool) error {
		_, err := f.svc.SetDirectPolicy.Do(ctx, f.callers[who], &SetDirectPolicyRequest{Project: "A", Enabled: on})
		return err
	}
	yes, no := true, false

	host.AgentSupport = &plugincompat.Advertisement{Features: []string{plugincompat.FeatureDirect}}
	allowed("both switches off", false)
	if err := set("operator", &yes); !Refused(err) {
		t.Errorf("an operator switched it on: %v", err)
	}
	if err := set("admin", nil); err == nil {
		t.Error("a request without enabled was accepted")
	}
	if err := set("admin", &yes); err != nil {
		t.Fatal(err)
	}
	allowed("only the project's on", false)
	if err := reg.Set(ctx, settings.KeyDirectEnabled, "true", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	allowed("both on", true)
	if p, err := f.svc.GetDirectPolicy.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"}); err != nil || *p != (DirectPolicy{ServerEnabled: true, Enabled: true}) {
		t.Errorf("%+v, %v", p, err)
	}
	host.AgentSupport = nil
	allowed("an agent that cannot", false)
	host.AgentSupport = &plugincompat.Advertisement{Features: []string{plugincompat.FeatureDirect}}
	if err := set("admin", &no); err != nil {
		t.Fatal(err)
	}
	allowed("only the server's on", false)
}
