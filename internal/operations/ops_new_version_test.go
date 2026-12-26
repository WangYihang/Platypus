package operations

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

func TestNewVersion(t *testing.T) {
	f := newFixture(t)
	reg := settings.New(f.db, nil)
	f.svc.settings = reg
	defer func(v string) { version.Version = v }(version.Version)
	told := func(running, newest, secureFrom string) NewVersion {
		t.Helper()
		version.Version = running
		if err := f.db.SetState(t.Context(), storage.StateNewVersion, storage.NewVersion{Version: newest, SecureFrom: secureFrom}); err != nil {
			t.Fatal(err)
		}
		n, err := f.svc.getNewVersion(t.Context(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return *n
	}
	for _, c := range []struct {
		running, newest, secureFrom string
		want                        NewVersion
	}{
		{"v2.1.0", "v2.2.0", "v2.1.0", NewVersion{Version: "v2.2.0"}},
		{"v2.1.0", "v2.2.0", "v2.1.1", NewVersion{Version: "v2.2.0", Security: true}},
		{"v2.1.0", "v2.2.0", "", NewVersion{Version: "v2.2.0"}},
		{"v2.2.0", "v2.2.0", "v2.2.0", NewVersion{}}, // upgraded since
		{"v2.1.0", "", "", NewVersion{}},
		{"main-9daf17f9", "v2.2.0", "v2.2.0", NewVersion{}},
		{"v0.0.0-dev+abc", "v2.2.0", "v2.2.0", NewVersion{}},
	} {
		if got := told(c.running, c.newest, c.secureFrom); got != c.want {
			t.Errorf("%s with %s out: %+v, want %+v", c.running, c.newest, got, c.want)
		}
	}
	version.Edition = "example.1"
	other := told("v2.1.0", "v2.2.0", "v2.2.0")
	if version.Edition = ""; other != (NewVersion{}) {
		t.Errorf("another edition: %+v", other)
	}
	if _, err := f.svc.hideNewVersion(t.Context(), &Call{}, &HideNewVersionRequest{Version: "v2.2.0"}); err != nil {
		t.Fatal(err)
	}
	if hidden, next := told("v2.1.0", "v2.2.0", "v2.2.0"), told("v2.1.0", "v2.2.1", ""); hidden != (NewVersion{}) || next.Version != "v2.2.1" {
		t.Errorf("hidden %+v, the next one %+v", hidden, next)
	}
	if err := reg.Set(t.Context(), settings.KeyNewVersionNotice, "false", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	if off := told("v2.1.0", "v2.2.1", ""); off != (NewVersion{}) {
		t.Errorf("switched off: %+v", off)
	}
}
