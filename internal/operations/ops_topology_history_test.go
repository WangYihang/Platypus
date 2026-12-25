package operations

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestTopologyHistory(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	noon := time.Now().UTC().Truncate(time.Hour).Add(-24 * time.Hour)
	at := func(min int) time.Time { return noon.Add(time.Duration(min) * time.Minute) }
	begin := func(host string, min int, way storage.SessionWay) {
		t.Helper()
		s := &storage.Session{ID: uuid.NewString(), ProjectID: "A", HostID: host, ConnectedAt: at(min)}
		if err := f.db.Sessions().Begin(ctx, s, way); err != nil {
			t.Fatal(err)
		}
	}
	db, web := f.dbA.ID, f.hostA.ID
	begin(web, -300, storage.SessionWay{})
	begin(web, -200, storage.SessionWay{}) // the last one before
	begin(db, -100, storage.SessionWay{Through: f.hostA.AgentID})
	begin(db, 10, storage.SessionWay{Why: "silent", Quiet: time.Minute})
	begin(db, 20, storage.SessionWay{Through: "ag-gone", Why: "faster"})
	begin(db, 90, storage.SessionWay{}) // after the end

	show := func(res *TopologyHistoryResult) (out []string) {
		for _, l := range res.Links {
			via := "?"
			if l.Via != nil {
				via = map[string]string{db: "db", web: "web"}[*l.Via]
			}
			if l.ThroughAnother {
				via = "another"
			}
			end := "-"
			if l.End != nil {
				end = fmt.Sprint(l.End.Sub(noon).Minutes())
			}
			out = append(out, fmt.Sprintf("%s %v-%s via %q %s", map[string]string{db: "db", web: "web"}[l.HostID], l.Start.Sub(noon).Minutes(), end, via, l.Why))
		}
		slices.Sort(out)
		return out
	}
	req := &TopologyHistoryRequest{Project: "A", From: at(0), To: at(60)}
	res, err := f.svc.TopologyHistory.Do(ctx, f.callers["viewer"], req)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := show(res), []string{`db -100-9 via "web" `, `db 10-20 via "" silent`, `db 20-90 via "another" faster`, `web -200-- via "" `}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	if _, err := f.svc.TopologyHistory.Do(ctx, f.callers["viewer"], &TopologyHistoryRequest{Project: "A", From: at(1), To: at(1)}); err == nil {
		t.Error("no time was taken")
	}
	counts, err := f.db.Sessions().CountWays(ctx, storage.AllHosts(), "A", at(0), at(60), 6)
	if err != nil || !slices.Equal(counts, []int{0, 1, 1, 0, 0, 0}) {
		t.Errorf("counts %v, %v", counts, err)
	}
}

// Rows of two servers whose clocks differ.
func TestInOrder(t *testing.T) {
	at := func(s int64) time.Time { return time.Unix(s, 0) }
	end := at(12)
	rows := inOrder([]storage.WayRow{{HostID: "b", Start: at(1)}, {HostID: "a", Start: at(10)}, {HostID: "a", Start: at(5), End: &end}})
	if rows[0].HostID != "a" || !rows[0].End.Equal(at(10)) || rows[1].End != nil || rows[2].End != nil {
		t.Errorf("%+v", rows)
	}
}
