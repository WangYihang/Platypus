package operations

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// countingCloser stands in for a link's connection.
type countingCloser struct{ n atomic.Int32 }

func (c *countingCloser) Close() error { c.n.Add(1); return nil }

func (c *countingCloser) closed() bool { return c.n.Load() > 0 }

// recordIssuedCert stores serial as issued to agentID in projectID,
// expiring at notAfter.
func recordIssuedCert(t *testing.T, db *storage.DB, projectID, agentID string, serial int64, notAfter time.Time) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.IssuedCerts().InsertTx(ctx, tx, &storage.IssuedCert{
		Serial: serial, ProjectID: projectID, AgentID: agentID, CertPEM: "x", PubKeyPEM: "x",
		IssuedAt: notAfter.Add(-time.Hour), NotBefore: notAfter.Add(-time.Hour), NotAfter: notAfter,
		IssuedReason: "enroll",
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// trackLink tracks a link of the fixture's host web-a proving serial,
// which expires at notAfter (zero: unknown).
func trackLink(t *testing.T, f *fixture, links *core.AgentLinkService, serial int64, notAfter time.Time) *countingCloser {
	t.Helper()
	if serial != 0 {
		recordIssuedCert(t, f.db, "A", f.hostA.AgentID, serial, notAfter)
	}
	c := &countingCloser{}
	untrack := links.Track(core.LinkCredential{
		AgentID: f.hostA.AgentID, ProjectID: "A", Serial: serial, Key: "x", NotAfter: notAfter,
	}, c)
	t.Cleanup(untrack)
	return c
}

// A link is closed by the first recheck at or after its certificate's
// NotAfter, judged by the injected clock, and not before.
func TestRecheckLinksAt_ClosesExpiredCert(t *testing.T) {
	f := newFixture(t)
	links := core.NewAgentLinkService()
	notAfter := time.Now().Add(time.Hour).Truncate(time.Second)
	c := trackLink(t, f, links, 11, notAfter)
	ctx := context.Background()

	if n := RecheckLinksAt(ctx, f.db, links, notAfter.Add(-time.Second)); n != 0 || c.closed() {
		t.Fatalf("recheck before expiry closed %d links", n)
	}
	if n := RecheckLinksAt(ctx, f.db, links, notAfter); n != 1 || !c.closed() {
		t.Fatalf("recheck at expiry closed %d links (closed=%v), want 1", n, c.closed())
	}
}

// Closing the link of an expired certificate leaves the agent's link
// on its renewed certificate (another serial) up.
func TestRecheckLinksAt_ExpiredKeepsRenewedLink(t *testing.T) {
	f := newFixture(t)
	links := core.NewAgentLinkService()
	now := time.Now().Truncate(time.Second)
	old := trackLink(t, f, links, 21, now.Add(-time.Minute))
	renewed := trackLink(t, f, links, 22, now.Add(90*24*time.Hour))

	if n := RecheckLinksAt(context.Background(), f.db, links, now); n != 1 {
		t.Fatalf("recheck closed %d links, want 1", n)
	}
	if !old.closed() {
		t.Fatal("link on the expired certificate stays up")
	}
	if renewed.closed() {
		t.Fatal("link on the renewed certificate was closed")
	}
}

// A link whose certificate expiry is unknown is not closed for expiry.
func TestRecheckLinksAt_UnknownExpiryKept(t *testing.T) {
	f := newFixture(t)
	links := core.NewAgentLinkService()
	c := trackLink(t, f, links, 31, time.Time{})
	if n := RecheckLinksAt(context.Background(), f.db, links, time.Now().Add(1000*time.Hour)); n != 0 || c.closed() {
		t.Fatalf("recheck closed %d links with unknown expiry", n)
	}
}

// The link of an agent whose host row is gone is closed.
func TestRecheckLinks_HostNotRecorded(t *testing.T) {
	f := newFixture(t)
	links := core.NewAgentLinkService()
	kept := trackLink(t, f, links, 0, time.Time{})
	gone := &countingCloser{}
	t.Cleanup(links.Track(core.LinkCredential{AgentID: "ag-gone", ProjectID: "A"}, gone))
	if n := RecheckLinks(context.Background(), f.db, links); n != 1 || !gone.closed() || kept.closed() {
		t.Fatalf("recheck closed %d links (gone %v, kept %v)", n, gone.closed(), kept.closed())
	}
}
