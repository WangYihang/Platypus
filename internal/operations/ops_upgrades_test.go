package operations

import (
	"context"
	"testing"
	"time"
)

func TestVersionCache_ReusesWithinTTL(t *testing.T) {
	now := time.Unix(1000, 0)
	c := newVersionCache(30 * time.Second)
	c.now = func() time.Time { return now }
	calls := 0
	version := "v1"
	fetch := func(context.Context) AgentRelease { calls++; return AgentRelease{Version: version} }

	if got := c.get(context.Background(), fetch).Version; got != "v1" || calls != 1 {
		t.Fatalf("first get = %q after %d fetches", got, calls)
	}
	version = "v2"
	now = now.Add(29 * time.Second)
	if got := c.get(context.Background(), fetch).Version; got != "v1" || calls != 1 {
		t.Fatalf("within TTL: %q after %d fetches; want cached v1", got, calls)
	}
	now = now.Add(2 * time.Second)
	if got := c.get(context.Background(), fetch).Version; got != "v2" || calls != 2 {
		t.Fatalf("after TTL: %q after %d fetches; want v2 from a second fetch", got, calls)
	}
}
