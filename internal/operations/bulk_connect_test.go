package operations

import (
	"context"
	"testing"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func answered(got *v2pb.ConnectCheckResponse) *v2pb.RpcResponse {
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConnectCheck{ConnectCheck: got}}
}

// A host has succeeded when an application could use the connection.
func TestConnectOutcome(t *testing.T) {
	found := func(results ...string) *v2pb.ConnectCheckResponse {
		out := &v2pb.ConnectCheckResponse{}
		for _, r := range results {
			out.Addresses = append(out.Addresses, &v2pb.ConnectCheckAddress{Address: "10.0.3.7", Result: r})
		}
		return out
	}
	withTLS := func(tls *v2pb.ConnectCheckTLS) *v2pb.ConnectCheckResponse {
		out := found("open")
		out.Tls = tls
		return out
	}
	for want, got := range map[string]*v2pb.ConnectCheckResponse{
		"":                   found("unreachable", "open"),
		"name_not_found":     {LookupError: "name_not_found"},
		"connection_refused": found("timeout", "connection_refused"),
		"timeout":            found("unreachable", "timeout"),
		"unreachable":        found("unreachable"),
		"tls_failed":         withTLS(&v2pb.ConnectCheckTLS{Error: "not_tls"}),
		"certificate":        withTLS(&v2pb.ConnectCheckTLS{Certificate: &v2pb.ConnectCheckCertificate{Problems: []string{"expired"}}}),
		"agent_error":        {Error: "the target is not a host and a port"},
	} {
		state := storage.BulkFailed
		if want == "" {
			state = storage.BulkSucceeded
		}
		if out := connectOutcome("a", answered(got), nil); out.code != want || out.state != state {
			t.Errorf("%v: %s %q, want %s %q", got, out.state, out.code, state, want)
		}
	}
}

func TestBulkConnect(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	links := fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		r := req.GetConnectCheck()
		if r.GetHost() != "db.internal" || r.GetPort() != 5432 || !r.GetTls() {
			t.Errorf("the agent was asked for %v", r)
		}
		return answered(&v2pb.ConnectCheckResponse{Addresses: []*v2pb.ConnectCheckAddress{{Address: "10.0.3.7", Result: "timeout", Ms: 5000}}})
	}, f.hostA.AgentID)
	svc := newBulkServer(f.db, links, "s/1", "").svc

	req := func() *BulkConnectRequest {
		return &BulkConnectRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.hostA.AgentID}},
			connectTask: connectTask{Address: "DB.internal.", Port: 5432, TLS: true},
		}
	}
	for _, wrong := range []connectTask{{"", 80, false}, {"10.0.0.0/24", 80, false}, {"a b", 80, false}, {"a", 0, false}, {"a", 65536, false}} {
		r := req()
		r.connectTask = wrong
		if _, err := svc.BulkConnect.Do(ctx, f.callers["operator"], r); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%+v: %v", wrong, err)
		}
	}
	if _, err := svc.BulkConnect.Do(ctx, f.callers["viewer"], req()); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("a viewer: %v", err)
	}

	result := func(taskID string) *BulkTaskHostView {
		ended(t, f.db, taskID)
		h, err := svc.GetBulkTaskHost.Do(ctx, f.callers["operator"], &BulkTaskHostRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: taskID}, Seq: "0"})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	task, err := svc.BulkConnect.Do(ctx, f.callers["operator"], req())
	if err != nil {
		t.Fatal(err)
	}
	if h := result(task.ID); task.Title != "db.internal:5432 (TLS)" || h.Code != "needs_agent_upgrade" || h.Connection != nil {
		t.Errorf("an old agent: %q, %+v", task.Title, h)
	}
	support := &plugincompat.Advertisement{Features: []string{plugincompat.FeatureConnectCheck}}
	if err := f.db.Hosts().SetAgentSupport(ctx, f.hostA.AgentID, support); err != nil {
		t.Fatal(err)
	}
	again, err := svc.RetryBulkTask.Do(ctx, f.callers["operator"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if h := result(again.ID); h.Code != "timeout" || h.Connection == nil || h.Connection.Addresses[0].Address != "10.0.3.7" {
		t.Errorf("the retry: %+v", h)
	}

	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"connection.check"}})
	if err != nil || len(rows) != 8 { // 5 wrong, 1 refused, 2 done
		t.Errorf("%d rows, %v", len(rows), err)
	}
}
