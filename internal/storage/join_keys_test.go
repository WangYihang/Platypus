package storage_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func newJoinKey(t *testing.T, db *storage.DB, p *storage.Project, u *user.User, id string, uses int, j storage.JoinKey) *storage.JoinToken {
	t.Helper()
	hash, expires := sha256.Sum256([]byte("secret")), time.Now().UTC().Add(time.Hour)
	k := &storage.JoinToken{JoinKey: j, EnrollmentToken: &storage.EnrollmentToken{
		TokenID: id, SecretHash: hash[:], ProjectID: p.ID, IssuedByUser: u.ID, IssuedAt: time.Now().UTC(), ExpiresAt: &expires, MaxUses: &uses, AutoApprove: true,
	}}
	k.Door = []byte("door of " + id)
	if err := db.EnrollmentTokens().CreateJoinKey(t.Context(), k); err != nil {
		t.Fatal(err)
	}
	return k
}

func TestJoinKeys(t *testing.T) {
	db := newTestDB(t)
	ctx := t.Context()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj, other := seedProject(t, db, "p1", "P1", admin), seedProject(t, db, "p2", "P2", admin)
	tokens := db.EnrollmentTokens()
	now := time.Now()
	n := 0
	use := func(id, ip, key string, at time.Time) (*storage.ConsumedToken, storage.EnrollmentTokenOutcome) {
		t.Helper()
		n++
		c, outcome, err := tokens.TryConsume(ctx, storage.TokenUse{
			TokenID: id, Secret: []byte("secret"), IP: ip, KeyHash: key, AgentID: fmt.Sprint("agent-", n), Now: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		return c, outcome
	}
	expect := func(id, ip, key string, at time.Time, want storage.EnrollmentTokenOutcome) *storage.ConsumedToken {
		t.Helper()
		c, got := use(id, ip, key, at)
		if got != want {
			t.Errorf("%s from %s: %s; want %s", id, ip, got, want)
		}
		return c
	}
	doors := func() int {
		t.Helper()
		p, err := db.Relay().Project(ctx, proj.ID, now, now)
		if err != nil {
			t.Fatal(err)
		}
		return len(p.Doors)
	}

	made := newJoinKey(t, db, proj, admin, "plt_a", 2, storage.JoinKey{
		ServerEndpoint: "p.example:9443", InKey: true, Addrs: []string{"10.0.0.5:7420"}, Networks: []string{"10.0.0.0/8", "fd00::/8"},
		Tags: [][2]string{{"env", "prod"}}, WritesTags: true,
	})
	expect("plt_a", "10.1.2.3", "k1", now, storage.EnrollmentOutcomeJoinOff)
	if doors() != 0 {
		t.Error("hosts are told of keys while it is off")
	}
	if err := db.Projects().SetJoinEnabled(ctx, proj.ID, true); err != nil {
		t.Fatal(err)
	}
	if doors() != 1 {
		t.Error("hosts are not told of the key")
	}
	expect("plt_a", "192.168.1.1", "k1", now, storage.EnrollmentOutcomeNetworkNotAllowed)
	expect("plt_a", "", "k1", now, storage.EnrollmentOutcomeNetworkNotAllowed)
	first := expect("plt_a", "::ffff:10.1.2.3", "k1", now, storage.EnrollmentOutcomeSuccess)
	if first.Join == nil || first.Join.ServerEndpoint != "p.example:9443" || !first.Join.WritesTags || !slices.Equal(first.Join.Tags, made.Tags) {
		t.Errorf("Join = %+v", first.Join)
	}
	one := fmt.Sprint("agent-", n)

	// The same request again, then another host, then the first after the key is used up.
	if c := expect("plt_a", "10.1.2.3", "k1", now.Add(9*time.Minute), storage.EnrollmentOutcomeRepeated); c.Before != one {
		t.Errorf("repeated: agent %q, want %q", c.Before, one)
	}
	expect("plt_a", "fd00::1", "k2", now, storage.EnrollmentOutcomeSuccess)
	expect("plt_a", "10.1.2.3", "k3", now, storage.EnrollmentOutcomeMaxUsesReached)
	if c := expect("plt_a", "10.1.2.3", "k1", now, storage.EnrollmentOutcomeRepeated); c.Before != one {
		t.Errorf("repeated when it is used up: agent %q", c.Before)
	}
	if c := expect("plt_a", "10.1.2.3", "k1", now.Add(10*time.Minute), storage.EnrollmentOutcomeRepeated); c.Before != "" {
		t.Errorf("repeated too late, but answered with %s", c.Before)
	}
	if doors() != 0 {
		t.Error("hosts are told of a key that is used up")
	}

	// A use that is given back can be used by the same request.
	if err := tokens.GiveBack(ctx, "plt_a", one); err != nil {
		t.Fatal(err)
	}
	expect("plt_a", "10.1.2.3", "k1", now, storage.EnrollmentOutcomeSuccess)

	newJoinKey(t, db, proj, admin, "plt_b", 5, storage.JoinKey{})
	expect("plt_b", "203.0.113.9", "k1", now.Add(2*time.Hour), storage.EnrollmentOutcomeExpired)
	expect("plt_b", "203.0.113.9", "k1", now, storage.EnrollmentOutcomeSuccess)
	if err := tokens.Revoke(ctx, "plt_b", admin.ID, "", now); err != nil {
		t.Fatal(err)
	}
	expect("plt_b", "203.0.113.9", "k1", now, storage.EnrollmentOutcomeRevoked)

	seedEnrollmentToken(t, db, "plt_plain", proj.ID, admin.ID, []byte("secret"), time.Hour, 1)
	if c := expect("plt_plain", "", "", now, storage.EnrollmentOutcomeSuccess); c.Join != nil {
		t.Error("another token is a join key")
	}
	plain, _, err := tokens.ListByProject(ctx, proj.ID, true, storage.PageOpts{})
	if err != nil || len(plain) != 1 || plain[0].TokenID != "plt_plain" {
		t.Errorf("tokens = %+v, %v", plain, err)
	}
	all := storage.JoinKeyFilter{Inactive: true}
	if page, _, err := tokens.JoinKeys(ctx, proj.ID, storage.JoinKeyFilter{}, storage.PageOpts{}); err != nil || len(page) != 0 {
		t.Errorf("good keys, after one is used up and one revoked: %+v, %v", page, err)
	}
	page, next, err := tokens.JoinKeys(ctx, proj.ID, all, storage.PageOpts{Limit: 1})
	if err != nil || len(page) != 1 || page[0].TokenID != "plt_b" || next == "" {
		t.Fatalf("first page = %+v, %q, %v", page, next, err)
	}
	page, next, err = tokens.JoinKeys(ctx, proj.ID, all, storage.PageOpts{Limit: 1, Cursor: next})
	if err != nil || len(page) != 1 || next != "" {
		t.Fatalf("second page = %+v, %q, %v", page, next, err)
	}
	if k := page[0]; k.TokenID != "plt_a" || k.Uses != 2 || !k.InKey || !slices.Equal(k.Addrs, made.Addrs) || !slices.Equal(k.Networks, made.Networks) || string(k.Door) != string(made.Door) {
		t.Errorf("read back: %+v", k)
	}
	if page, _, err := tokens.JoinKeys(ctx, other.ID, all, storage.PageOpts{}); err != nil || len(page) != 0 {
		t.Errorf("another project has %+v, %v", page, err)
	}

	// Without an end and a limit it is good until it is revoked.
	hash := sha256.Sum256([]byte("secret"))
	if err := tokens.CreateJoinKey(ctx, &storage.JoinToken{JoinKey: storage.JoinKey{Door: []byte("c")}, EnrollmentToken: &storage.EnrollmentToken{
		TokenID: "plt_c", SecretHash: hash[:], ProjectID: proj.ID, IssuedByUser: admin.ID, IssuedAt: now, AutoApprove: true,
	}}); err != nil {
		t.Fatal(err)
	}
	expect("plt_c", "", "k1", now.AddDate(20, 0, 0), storage.EnrollmentOutcomeSuccess)
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID, AgentID: fmt.Sprint("agent-", n), Hostname: "web", MachineID: "m-web"})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{host.ID: 1, "another": 0} {
		if page, _, err := tokens.JoinKeys(ctx, proj.ID, storage.JoinKeyFilter{HostID: id}, storage.PageOpts{}); err != nil || len(page) != want {
			t.Errorf("good keys of host %s: %+v, %v; want %d", id, page, err, want)
		}
	}
	if doors() != 1 {
		t.Error("hosts are not told of a key without an end")
	}
}

func TestJoinKeys_Limit(t *testing.T) {
	db := newTestDB(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "P1", admin)
	for i := range storage.MaxJoinKeys {
		newJoinKey(t, db, proj, admin, fmt.Sprint("plt_", i), 1, storage.JoinKey{})
	}
	expires, uses := time.Now().Add(time.Hour), 1
	more := &storage.JoinToken{EnrollmentToken: &storage.EnrollmentToken{
		TokenID: "plt_more", SecretHash: []byte("x"), ProjectID: proj.ID, IssuedByUser: admin.ID, IssuedAt: time.Now(), ExpiresAt: &expires, MaxUses: &uses,
	}}
	if err := db.EnrollmentTokens().CreateJoinKey(t.Context(), more); !errors.Is(err, storage.ErrTooManyJoinKeys) {
		t.Errorf("one too many: %v", err)
	}
	if err := db.EnrollmentTokens().Revoke(t.Context(), "plt_0", admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.EnrollmentTokens().CreateJoinKey(t.Context(), more); err != nil {
		t.Errorf("after one was revoked: %v", err)
	}
}

// Many clones at once: no more hosts than allowed, and none twice.
func TestJoinKeys_AtOnce(t *testing.T) {
	db := newTestDBFile(t)
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "P1", admin)
	if err := db.Projects().SetJoinEnabled(t.Context(), proj.ID, true); err != nil {
		t.Fatal(err)
	}
	newJoinKey(t, db, proj, admin, "plt_a", 7, storage.JoinKey{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[storage.EnrollmentTokenOutcome]int{}
	for i := range 20 {
		wg.Go(func() {
			_, o, err := db.EnrollmentTokens().TryConsume(t.Context(), storage.TokenUse{
				TokenID: "plt_a", Secret: []byte("secret"), KeyHash: fmt.Sprint(i), AgentID: fmt.Sprint("agent-", i), Now: time.Now(),
			})
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			got[o]++
		})
	}
	wg.Wait()
	if got[storage.EnrollmentOutcomeSuccess] != 7 || got[storage.EnrollmentOutcomeMaxUsesReached] != 13 {
		t.Errorf("outcomes = %v", got)
	}
}
