package inventory

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// raiseLogin opens an alert login_after_failures about each of the hosts.
func raiseLogin(t *testing.T, db *storage.DB, at time.Time, address string, hosts ...*storage.Host) {
	t.Helper()
	ctx := context.Background()
	rule := &storage.AlertRule{ProjectID: hosts[0].ProjectID, Kind: storage.AlertLoginAfterFailures, Builtin: true, Name: "Login", Severity: "critical", Enabled: true}
	if err := db.Alerts().EnsureBuiltinRules(ctx, rule.ProjectID, []storage.AlertRule{*rule}, at); err != nil {
		t.Fatal(err)
	}
	rules, err := db.Alerts().EnabledRules(ctx)
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules %v, %v", rules, err)
	}
	var c storage.AlertChanges
	for _, h := range hosts {
		c.Raise = append(c.Raise, storage.AlertRaise{Rule: rules[0], HostID: h.ID, Hostname: h.Hostname, Subject: h.ID + " " + address, Severity: "critical", Title: "login"})
	}
	if err := db.Alerts().Apply(ctx, c, at); err != nil {
		t.Fatal(err)
	}
}

// soonerScheduler records what it collects in ran and in the statuses.
type soonerScheduler struct {
	*Scheduler
	at  time.Time
	mu  sync.Mutex
	ran []string
	err string
}

func newSoonerScheduler(db *storage.DB, at time.Time, agents ...string) *soonerScheduler {
	s := &soonerScheduler{at: at}
	s.Scheduler = &Scheduler{
		db: db, settings: twoIntervals{24 * time.Hour, time.Hour}, logger: discardLogger(), lanes: lanes(),
		now:       func() time.Time { return s.at },
		connected: func() []string { return agents },
		collect: func(ctx context.Context, h *storage.Host, kind, trigger string) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			if trigger == storage.InventoryTriggerAlert {
				s.ran = append(s.ran, kind)
			}
			return db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, kind, trigger, s.at.Unix(), s.err, nil)
		},
	}
	return s
}

// after moves the time on by d, minute by minute, and returns what was
// collected because of an alert meanwhile.
func (s *soonerScheduler) after(d time.Duration) []string {
	s.ran = nil
	for end := s.at.Add(d); s.at.Before(end); {
		s.at = s.at.Add(time.Minute)
		s.Sweep(context.Background())
	}
	slices.Sort(s.ran)
	return s.ran
}

// rested moves the time on until the last collection is longer ago than the
// pause. The daily turn of a host depends on its random ID, so it may come
// just before a login, and what the login causes then has to wait.
func (s *soonerScheduler) rested(t *testing.T) {
	t.Helper()
	for {
		agents, err := s.db.InventoryStatuses().ByAgent(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		last := int64(0)
		for _, st := range agents["agent-a"].Statuses {
			last = max(last, st.LastAttemptUnix)
		}
		if s.at.Unix()-last >= int64(soonerPause.Seconds()) {
			return
		}
		s.after(time.Minute)
	}
}

func (s *soonerScheduler) want(t *testing.T, what string, d time.Duration, each int) {
	t.Helper()
	count := map[string]int{}
	for _, kind := range s.after(d) {
		count[kind]++
	}
	for _, kind := range SoonerKinds {
		if count[kind] != each {
			t.Errorf("%s: %v; want each of %v %d times", what, count, SoonerKinds, each)
			return
		}
	}
	if each > 0 && len(count) != len(SoonerKinds) {
		t.Errorf("%s: %v; want only %v", what, count, SoonerKinds)
	}
}

func TestSoonerAfterALogin(t *testing.T) {
	db, host := newInventoryTestDB(t)
	setAgent(t, db, host, "agent-a")
	start := time.Unix(2_000_000_000, 0)
	s := newSoonerScheduler(db, start, "agent-a")
	s.want(t, "no alert", 3*time.Hour, 0)

	s.rested(t)
	raiseLogin(t, db, s.at, "203.0.113.9", host)
	s.want(t, "at once", time.Minute, 1)
	s.want(t, "not again at once", 2*time.Minute, 0)
	raiseLogin(t, db, s.at, "203.0.113.10", host)
	s.want(t, "another login, with a pause", 2*time.Minute, 0)
	s.want(t, "after the pause", 2*time.Minute, 1)
	// A turn comes at a minute of its own, so the first is up to 66 minutes
	// after the one at once.
	if n := len(s.after(23*time.Hour)) / len(SoonerKinds); n < 21 || n > 23 {
		t.Errorf("collected %d times in 23 hours; want every hour", n)
	}
	s.after(time.Hour)
	s.want(t, "a day later", 3*time.Hour, 0)

	// The same address again: the alert is still open and begins anew.
	s.rested(t)
	raiseLogin(t, db, s.at, "203.0.113.9", host)
	s.want(t, "again", time.Minute, 1)
	page, _, err := db.Alerts().List(context.Background(), storage.AllHosts(), storage.AlertFilter{ProjectID: host.ProjectID, Kinds: []string{storage.AlertLoginAfterFailures}, Limit: 10})
	if err != nil || len(page) != 2 {
		t.Fatalf("alerts %v, %v", page, err)
	}
	if _, err := db.Alerts().Acknowledge(context.Background(), storage.AllHosts(), host.ProjectID, []string{storage.AlertLoginAfterFailures}, []string{page[0].ID, page[1].ID}, "u", s.at); err != nil {
		t.Fatal(err)
	}
	s.want(t, "acknowledged", 3*time.Hour, 0)
}

func TestSoonerObeysTheSwitches(t *testing.T) {
	db, host := newInventoryTestDB(t)
	setAgent(t, db, host, "agent-a")
	ctx := context.Background()
	s := newSoonerScheduler(db, time.Unix(2_000_000_000, 0), "agent-a")
	s.after(15 * time.Minute)
	policy := func(mode string, skip ...string) {
		t.Helper()
		p := &storage.InventoryPolicy{ProjectID: host.ProjectID, HostID: host.ID, Mode: mode, UpdatedAtUnix: 1, Skip: map[string]bool{}}
		for _, kind := range skip {
			p.Skip[kind] = true
		}
		if err := db.InventoryPolicies().Put(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	policy(storage.InventoryModeFull, storage.InventoryKindHistory)
	raiseLogin(t, db, s.at, "203.0.113.9", host)
	if got := s.after(time.Minute); !slices.Equal(got, []string{"autostart", "containers"}) {
		t.Errorf("history switched off: %v", got)
	}
	policy(storage.InventoryModeDisabled)
	s.want(t, "collection disabled", 3*time.Hour, 0)
	policy(storage.InventoryModeFull)
	s.settings = twoIntervals{0, time.Hour}
	s.want(t, "schedule off", 3*time.Hour, 0)
	// Failures keep their growing pause: 5, 10, 20 and 40 minutes.
	s.settings, s.err = twoIntervals{24 * time.Hour, time.Hour}, "broken"
	s.want(t, "failing", 80*time.Minute, 5)
}

// Only the hosts with the newest logins, and nobody waits for them.
func TestSoonerIsBounded(t *testing.T) {
	db, host := newInventoryTestDB(t)
	ctx := context.Background()
	now := time.Unix(2_000_000_000, 0)
	var hosts []*storage.Host
	for i := range SoonerHosts + 1 {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: host.ProjectID, MachineID: fmt.Sprintf("m-%d", i), Fingerprint: fmt.Sprintf("fp-%d", i), Hostname: fmt.Sprintf("h%d", i), OS: "linux", SeenAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, h)
	}
	raiseLogin(t, db, now.Add(-time.Minute), "203.0.113.9", hosts[0])
	raiseLogin(t, db, now, "203.0.113.9", hosts[1:]...)
	sooner, err := LoadSooner(ctx, db, now)
	if err != nil || len(sooner) != SoonerHosts || sooner.Collects(hosts[0].ID, storage.InventoryKindAutostart) || !sooner.Until(hosts[0].ID).IsZero() {
		t.Fatalf("%d hosts, %v; want %d without the oldest", len(sooner), err, SoonerHosts)
	}
	if got := sooner.Until(hosts[1].ID); !got.Equal(now.Add(24 * time.Hour)) {
		t.Errorf("until %v", got)
	}

	setAgent(t, db, hosts[1], "agent-a")
	setAgent(t, db, host, "agent-b")
	s := newSoonerScheduler(db, now, "agent-a", "agent-b")
	block, sooners := make(chan struct{}), make(chan struct{}, len(SoonerKinds))
	s.collect = func(_ context.Context, h *storage.Host, _, trigger string) error {
		if trigger == storage.InventoryTriggerAlert {
			sooners <- struct{}{}
			<-block
		}
		return nil
	}
	last := len(s.lanes) - 1
	go s.sweep(ctx, s.lanes[last], 0)
	<-sooners
	for _, l := range s.lanes[:last] {
		if n := s.sweep(ctx, l, 0); n == 0 {
			t.Error("the other collections waited")
		}
	}
	close(block)
}
