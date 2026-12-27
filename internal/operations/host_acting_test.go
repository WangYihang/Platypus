package operations

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Who asked leaves, a second one asks, and it is done once, to its end.
func TestContainerAction_GoesOnAndOnlyOnce(t *testing.T) {
	stopping, answer := make(chan struct{}), make(chan struct{})
	d := newDockerHost(t, func(command string) ran {
		if strings.HasPrefix(command, "docker inspect") {
			return ran{stdout: "false\n"}
		}
		close(stopping)
		<-answer
		return ran{}
	})
	req := &ContainerActionRequest{HostTarget: d.target(), Container: webID}
	gone, leave := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() {
		_, err := d.svc.StopContainer.Do(gone, d.operator(), req)
		ended <- err
	}()
	<-stopping
	leave()
	d.ranCommands()
	if _, err := d.svc.RestartContainer.Do(t.Context(), d.operator(), req); KindOf(err) != apierror.CodeConflict {
		t.Errorf("a second one: %v", err)
	}
	if ran := d.ranCommands(); len(ran) != 0 {
		t.Errorf("the second one ran %v", ran)
	}
	status := func() []Acting {
		t.Helper()
		st, err := d.svc.GetInventoryStatus.Do(t.Context(), d.rest("viewer"), &InventoryStatusRequest{HostTarget: d.target()})
		if err != nil {
			t.Fatal(err)
		}
		return st.Actions
	}
	if a := status(); len(a) != 1 || a[0].SinceUnix == 0 || a[0] != (Acting{Kind: "container", Target: webID, Action: "stop", SinceUnix: a[0].SinceUnix}) {
		t.Errorf("the status: %+v", a)
	}
	close(answer)
	if err := <-ended; err != nil {
		t.Errorf("the first: %v", err)
	}
	if a := status(); len(a) != 0 {
		t.Errorf("afterwards: %+v", a)
	}
	if rows := d.rows(t, "container.stop"); len(rows) != 1 || rows[0].Outcome != storage.OutcomeSuccess {
		t.Errorf("rows %+v", rows)
	}
	if ct, err := d.db.Containers().Find(t.Context(), d.dbA.ID, webID); err != nil || ct.State != "exited" {
		t.Errorf("%+v %v, want it collected again", ct, err)
	}
}

func TestServiceAction_GoesOnAndOnlyOnce(t *testing.T) {
	f := newFixture(t)
	var asked []string
	restarting, answer := make(chan struct{}), make(chan struct{})
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		asked = append(asked, string(req.GetPluginCall().GetPayload()))
		close(restarting)
		<-answer
		return pluginReply(map[string]any{"ok": true})
	}, f.hostA.AgentID)})
	act := func(ctx context.Context, action string) error {
		_, err := f.svc.BulkPluginCall.Do(ctx, f.callers["admin"], &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.hostA.AgentID}},
			PluginID:    "com.platypus.sys-systemd-linux", Method: "unit_action", Payload: []byte(`{"name":"nginx.service","action":"` + action + `"}`),
		})
		return err
	}
	gone, leave := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- act(gone, "restart") }()
	<-restarting
	leave()
	if err := act(t.Context(), "stop"); KindOf(err) != apierror.CodeConflict {
		t.Errorf("a second one: %v", err)
	}
	if a := inventoryStatus(t, f).Actions; len(a) != 1 || a[0].Kind != "service" || a[0].Target != "nginx.service" || a[0].Action != "restart" {
		t.Errorf("the status: %+v", a)
	}
	close(answer)
	if err := <-ended; err != nil || !slices.Equal(asked, []string{`{"name":"nginx.service","action":"restart"}`}) {
		t.Errorf("the first: %v, asked %v", err, asked)
	}
	if a := inventoryStatus(t, f).Actions; len(a) != 0 {
		t.Errorf("afterwards: %+v", a)
	}

	// What a server did when it stopped is not being done for ever.
	if _, _, err := f.db.HostWork().BeginAct(t.Context(), f.hostA, f.callers["admin"].UserID, "service:nginx.service", "stop", time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	if a := inventoryStatus(t, f).Actions; len(a) != 1 {
		t.Errorf("before the restart: %+v", a)
	}
	if _, err := f.db.HostWork().DeleteHeld(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a := inventoryStatus(t, f).Actions; len(a) != 0 {
		t.Errorf("after the restart: %+v", a)
	}
}
