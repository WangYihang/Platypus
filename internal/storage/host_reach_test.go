package storage_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestHostLimitWithin(t *testing.T) {
	for _, tc := range []struct {
		own, outer storage.HostLimit
		want       bool
	}{
		{nil, nil, true},
		{storage.HostLimit{"role=web"}, nil, true},
		{nil, storage.HostLimit{"role=web"}, false},
		{storage.HostLimit{"role=web"}, storage.HostLimit{"role=web"}, true},
		{storage.HostLimit{"role=web"}, storage.HostLimit{"role"}, true},
		{storage.HostLimit{"role"}, storage.HostLimit{"role=web"}, false},
		{storage.HostLimit{"role=db"}, storage.HostLimit{"role=web"}, false},
		{storage.HostLimit{"env=prod", "role=web"}, storage.HostLimit{"role=web"}, true},
		{storage.HostLimit{"role=web"}, storage.HostLimit{"env=prod", "role=web"}, false},
	} {
		if got := tc.own.Within(tc.outer); got != tc.want {
			t.Errorf("%q within %q: %v", tc.own, tc.outer, got)
		}
	}
}

func TestReachedHosts(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	one, two := seedProject(t, db, "p1", "one", admin), seedProject(t, db, "p2", "two", admin)
	web, both, bare, other := seedHost(t, db, one.ID, "web"), seedHost(t, db, one.ID, "both"), seedHost(t, db, one.ID, "bare"), seedHost(t, db, two.ID, "other")
	for _, tag := range []struct{ host, key, value string }{
		{web.ID, "role", "web"}, {both.ID, "role", "web"}, {both.ID, "env", "prod"}, {bare.ID, "role", "db"},
	} {
		if err := db.HostAnnotations().SetTag(ctx, tag.host, one.ID, tag.key, tag.value, "admin", 1); err != nil {
			t.Fatal(err)
		}
	}
	all := []string{web.ID, both.ID, bare.ID, other.ID}
	limited := func(tags ...string) storage.HostReach {
		return storage.LimitedHosts(map[string]storage.HostLimit{one.ID: tags})
	}
	for name, tc := range map[string]struct {
		reach storage.HostReach
		want  []string
	}{
		"nothing asked":          {storage.HostReach{}, nil},
		"all":                    {storage.AllHosts(), all},
		"no limit":               {limited(), all},
		"one tag":                {limited("role=web"), []string{web.ID, both.ID, other.ID}},
		"any value":              {limited("role"), all},
		"two tags":               {limited("role=web", "env"), []string{both.ID, other.ID}},
		"a tag that no host has": {limited("role=we"), []string{other.ID}},
		"unreadable":             {limited(""), []string{other.ID}},
	} {
		got, err := db.Hosts().Reached(ctx, tc.reach, all...)
		if err != nil {
			t.Fatal(name, err)
		}
		if ids := slices.Sorted(maps.Keys(got)); !slices.Equal(ids, slices.Sorted(slices.Values(tc.want))) {
			t.Errorf("%s: %v, want %v", name, ids, tc.want)
		}
	}
	if keys := []string{storage.AllHosts().Key(), limited("a").Key(), limited("b").Key(), storage.HostReach{}.Key()}; keys[0] != "" || keys[1] == keys[2] || keys[3] == "" {
		t.Errorf("keys %q", keys)
	}
}

// A limit is kept by a change of the role, protects its keys, and one that
// cannot be read shows nothing.
func TestMemberHostLimit(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	admin, li := seedUser(t, db, "admin", user.RoleAdmin), seedUser(t, db, "li", user.RoleViewer)
	proj := seedProject(t, db, "p1", "one", admin)
	if err := db.Projects().InsertMember(ctx, li.ID, storage.Membership{ProjectID: proj.ID, Role: "viewer", Hosts: storage.HostLimit{"role=web", "env"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().AddMember(ctx, proj.ID, li.ID, user.RoleOperator); err != nil {
		t.Fatal(err)
	}
	limit := func() storage.HostLimit {
		t.Helper()
		m, err := db.Projects().Member(ctx, proj.ID, li.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m.Hosts
	}
	if got := limit(); !slices.Equal(got, storage.HostLimit{"role=web", "env"}) {
		t.Errorf("limit %q", got)
	}
	if keys, err := db.Projects().ProtectedTagKeys(ctx, proj.ID); err != nil || !slices.Equal(keys, []string{"env", "role"}) {
		t.Errorf("protected %q %v", keys, err)
	}
	for _, column := range []string{"role=web", "[]", "null", "{}"} {
		if _, err := db.ExecContext(ctx, `UPDATE project_members SET host_tags = ? WHERE user_id = ?`, column, li.ID); err != nil {
			t.Fatal(err)
		}
		reach := storage.LimitedHosts(map[string]storage.HostLimit{proj.ID: limit()})
		got, err := db.Hosts().Reached(ctx, reach, seedHost(t, db, proj.ID, "m1").ID)
		if err != nil || len(got) != 0 {
			t.Errorf("%s reaches %v %v", column, got, err)
		}
	}
}

func TestAlertWithoutOtherHosts(t *testing.T) {
	through := sentence.Of("indirect_through", "It is connected through %s. Without a host that connects it, it goes offline.", "host", "db-1. Without a")
	behind := sentence.Of("last_seen", "Last seen %s.", "time", "noon").
		And(sentence.Of("offline_behind", "Hosts that reached the server through it and are offline too: %d.", "count", 3))
	for name, tc := range map[string]struct {
		detail sentence.Text
		want   string
		codes  []string
	}{
		"through": {through, "It is connected through another host. Without a host that connects it, it goes offline.", []string{"indirect_through_another"}},
		"behind":  {behind, "Last seen noon.", []string{"last_seen"}},
	} {
		alert := storage.Alert{ProjectID: "p", Detail: tc.detail.String(), Texts: storage.AlertTexts{Detail: tc.detail}}
		whole := alert
		whole.HideOtherHosts(storage.AllHosts())
		if whole.Detail != tc.detail.String() {
			t.Errorf("%s: without a limit: %q", name, whole.Detail)
		}
		alert.HideOtherHosts(storage.LimitedHosts(map[string]storage.HostLimit{"p": {"role=web"}}))
		var codes []string
		for _, s := range alert.Texts.Detail {
			codes = append(codes, s.Code)
		}
		if alert.Detail != tc.want || !slices.Equal(codes, tc.codes) {
			t.Errorf("%s: %q, %v", name, alert.Detail, codes)
		}
	}
}
