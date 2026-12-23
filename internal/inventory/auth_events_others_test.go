package inventory

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// amongFailed is a journal with a login and a sudo far behind more failed
// logins than a collection takes.
func amongFailed(now time.Time) *loginAgent {
	events := failedLogins("journal", 200, now)
	events = append(events,
		loginAt("journal", "login", "alice", now.Add(-100*time.Second-500*time.Millisecond)),
		loginAt("journal", "sudo", "bob", now.Add(-250*time.Second-500*time.Millisecond)))
	slices.SortFunc(events, func(a, b item) int { return int(b["ts_us"].(int64) - a["ts_us"].(int64)) })
	return &loginAgent{logs: map[string][]item{"journal": events}, perPage: 5, covers: map[string]any{"journal": int64(1)}}
}

func (c *loginCollection) has(user string) bool {
	return slices.Contains(strings.Fields(c.users("journal")), user)
}

func TestCollectAuthEvents_OthersComeBeforeFailedLogins(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	c := newLoginCollection(t, amongFailed(now))
	c.limits.events = 10
	res := c.collect()
	// 10 as the newest, 10 more from filling the gap, and the two.
	if res.NewEvents != 22 || !c.has("alice") || !c.has("bob") {
		t.Fatalf("%+v: %s", res, c.users("journal"))
	}
	gaps := c.state("log").Gaps
	if len(gaps) != 1 || gaps[0].Cursor == "" || gaps[0].OthersCursor != "" {
		t.Fatalf("gaps = %+v", gaps)
	}
	// The failed ones are not lost, and nothing comes twice.
	for range 20 {
		c.collect()
	}
	if got := len(strings.Fields(c.users("journal"))); got != 202 || len(c.state("log").Gaps) != 0 {
		t.Fatalf("%d events, gaps %+v", got, c.state("log").Gaps)
	}
}

// What does not fit in one collection goes on in the next, before failed
// logins.
func TestCollectAuthEvents_OthersGoOnLater(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	c := newLoginCollection(t, amongFailed(now))
	c.limits.events, c.limits.pages = 5, 15
	c.collect()
	if !c.has("alice") || c.has("bob") || c.state("log").Gaps[0].OthersCursor == "" {
		t.Fatalf("first: %s, %+v", c.users("journal"), c.state("log").Gaps)
	}
	c.collect()
	if !c.has("bob") {
		t.Fatalf("second: %s, %+v", c.users("journal"), c.state("log").Gaps)
	}
}

// A collector that does not know the request gives what it gave before,
// and is asked again when it may be a newer one.
func TestCollectAuthEvents_OthersWithAnOldCollector(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	a := amongFailed(now)
	a.old = true
	c := newLoginCollection(t, a)
	c.limits.events = 10
	if res := c.collect(); res.NewEvents != 20 {
		t.Fatalf("%+v: %s", res, c.users("journal"))
	}
	a.old = false
	c.collect()
	if !c.has("alice") || !c.has("bob") {
		t.Fatalf("after the update: %s", c.users("journal"))
	}
}
