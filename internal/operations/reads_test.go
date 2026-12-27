package operations

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// slowReads has hosts that answer a plugin call when answer is closed.
func slowReads(t *testing.T) (f *fixture, answer chan struct{}, calls *atomic.Int32) {
	t.Helper()
	f, answer, calls = newFixture(t), make(chan struct{}), &atomic.Int32{}
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		calls.Add(1)
		<-answer
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{
			Payload: []byte(`{"packages":[{"name":"tar","version":"1"}],"backend":"apt"}`),
		}}}
	}, f.hostA.AgentID)})
	f.svc.readWait = 0
	for _, c := range f.callers {
		c.Origin = OriginREST
	}
	return f, answer, calls
}

func inventoryStatus(t *testing.T, f *fixture) *InventoryStatusResult {
	t.Helper()
	st, err := f.svc.GetInventoryStatus.Do(t.Context(), f.callers["viewer"], &InventoryStatusRequest{HostTarget: HostTarget{HostID: f.hostA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// readEnded waits until nothing is read from the host.
func readEnded(t *testing.T, f *fixture, host *storage.Host) {
	t.Helper()
	for {
		reading, _, err := f.db.HostWork().OnHost(t.Context(), host.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(reading) == 0 {
			return
		}
		select {
		case <-t.Context().Done():
			t.Fatal("still reading", reading)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// Who asked leaves, a second one asks, and it is read once and stored.
func TestRead_GoesOnAndOnlyOnce(t *testing.T) {
	f, answer, calls := slowReads(t)
	req := &RefreshRequest{HostTarget: HostTarget{HostID: f.hostA.ID}}
	gone, leave := context.WithCancel(t.Context())
	_, err := f.svc.RefreshHostHardware.Do(gone, f.callers["operator"], req)
	on, ok := errors.AsType[*StillReading](err)
	if !ok || on.Read != storage.InventoryKindHardware || on.SinceUnix == 0 {
		t.Fatalf("the first answer: %v", err)
	}
	leave()
	_, err = f.svc.RefreshHostHardware.Do(t.Context(), f.callers["admin"], req)
	if again, ok := errors.AsType[*StillReading](err); !ok || again.SinceUnix != on.SinceUnix {
		t.Fatalf("the second: %v", err)
	}
	mcp := *f.callers["operator"]
	mcp.Origin = OriginMCP
	if _, err := f.svc.RefreshHostHardware.Do(t.Context(), &mcp, req); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("a model: %v", err)
	}
	for _, k := range inventoryStatus(t, f).Kinds {
		if (k.ReadingSinceUnix == on.SinceUnix) != (k.Kind == on.Read) {
			t.Errorf("%s is read since %d", k.Kind, k.ReadingSinceUnix)
		}
	}
	if work, err := f.svc.ListHostWork.Do(t.Context(), f.callers["admin"], &HostWorkRequest{HostTarget: HostTarget{HostID: f.hostA.ID}}); err != nil || len(work.Work) != 0 {
		t.Errorf("it counts as somebody at work: %+v %v", work, err)
	}
	close(answer)
	readEnded(t, f, f.hostA)
	statuses, err := f.db.InventoryStatuses().ListByHost(t.Context(), f.hostA.ID)
	if err != nil || statuses[on.Read] == nil || statuses[on.Read].LastAttemptUnix < on.SinceUnix {
		t.Fatalf("not stored: %+v %v", statuses, err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("the host was asked %d times", n)
	}
}

// What a server read when it stopped is not being read for ever.
func TestRead_AfterARestart(t *testing.T) {
	f, answer, _ := slowReads(t)
	req := &ReadHostListsRequest{Project: f.hostA.ProjectID, HostIDs: []string{f.hostA.ID}, Section: storage.HostListPackages}
	if _, _, err := f.db.HostWork().BeginRead(t.Context(), f.hostA, f.callers["operator"].UserID, inventory.ListRead(storage.HostListPackages), time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	read := func() HostListRead {
		t.Helper()
		got, err := f.svc.ReadHostLists.Do(t.Context(), f.callers["operator"], req)
		if err != nil {
			t.Fatal(err)
		}
		return got.Hosts[0]
	}
	if got := read(); got.Reading == nil || got.Reading.SinceUnix != 1000 {
		t.Fatalf("while the other reads: %+v", got)
	}
	if _, err := f.db.HostWork().DeleteHeld(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Reading == nil || got.Reading.SinceUnix == 1000 {
		t.Fatalf("after the restart: %+v", got)
	}
	close(answer)
	readEnded(t, f, f.hostA)
	st := inventoryStatus(t, f)
	if len(st.Reads) != 1 || st.Reads[0].Read != "list_packages" || st.Reads[0].LastSuccessUnix == 0 || st.Reads[0].ReadingSinceUnix != 0 {
		t.Errorf("the status: %+v", st.Reads)
	}
}
