package operations

import (
	"io"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Who restarts a service is named to others with a terminal on that host, and
// not when only they have one there.
func TestTellWorkers(t *testing.T) {
	f := newFixture(t)
	var told []HostAct
	f.svc = New(Deps{DB: f.db, HostActs: func(a HostAct) { told = append(told, a) },
		Links: fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: []byte(`{"ok":true}`)}}}
		}, f.hostA.AgentID)})
	open := func(role string) {
		term, err := f.svc.OpenTerminal.Do(t.Context(), f.callers[role], &TerminalRequest{HostTarget: HostTarget{HostID: f.hostA.ID}})
		if err != nil {
			t.Fatal(err)
		}
		_, closed := term.WatchAccess(t.Context())
		t.Cleanup(closed)
	}
	act := func(action string) {
		_, err := f.svc.BulkPluginCall.Do(t.Context(), f.callers["admin"], &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.hostA.AgentID}},
			PluginID:    "com.platypus.sys-systemd-linux", Method: "unit_action", Payload: []byte(`{"name":"nginx.service","action":"` + action + `"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	open("admin")
	act("restart")
	if len(told) != 0 {
		t.Fatalf("told of what they did themselves: %+v", told)
	}
	open("operator")
	act("start") // nothing ends
	act("restart")
	if len(told) != 2 || told[0].AtMs == 0 {
		t.Fatalf("%+v, want the restart and its end", told)
	}
	want := HostAct{
		ProjectID: "A", HostID: f.hostA.ID, UserID: "u-a-admin", Username: "a-admin", Action: ActRestartService, Target: "nginx.service", AtMs: told[0].AtMs,
	}
	if told[0] != want {
		t.Errorf("%+v, want %+v", told[0], want)
	}
	want.End = ActDone
	if told[1] != want {
		t.Errorf("%+v, want %+v", told[1], want)
	}

	// A task has the name of who made it.
	f.svc.bulk.HostActs = f.svc.hostActs
	f.svc.bulk.tellWorkers(t.Context(), &storage.BulkTask{ProjectID: "A", CreatedBy: "u-a-admin"}, ActInstallUpdates, f.hostA)
	if len(told) != 3 || told[2].Username != "a-admin" {
		t.Errorf("%+v, want the updates of a-admin", told)
	}
}

func TestEndOfAct(t *testing.T) {
	reply := func(payload, refused string) *BulkReply {
		return &BulkReply{Err: refused, Resp: &v2pb.RpcResponse{Error: refused, Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: []byte(payload)}}}}
	}
	for name, c := range map[string][2]string{
		"done":            {endOf(nil), ActDone},
		"offline":         {endOf(Errorf(apierror.CodeOffline, "not connected")), ActFailed},
		"docker refused":  {endOf(containerError("Error: no space left on device")), ActFailed},
		"container slow":  {endOf(errContainerSlow), ActUnknown},
		"connection lost": {endOf(&Error{Kind: apierror.CodeUpstream, Err: io.EOF}), ActUnknown},
		"service done":    {endOfService(reply(`{"ok":true}`, "")), ActDone},
		"service failed":  {endOfService(reply(`{"ok":false,"output":"Access is denied"}`, "")), ActFailed},
		"service slow":    {endOfService(reply(`{"ok":false,"output":"timed out after 25000 ms"}`, "")), ActUnknown},
		"plugin refused":  {endOfService(reply("", "action_not_allowed")), ActFailed},
		"service offline": {endOfService(&BulkReply{Err: offlineReplyPrefix + "a"}), ActFailed},
		"no answer":       {endOfService(&BulkReply{Err: "EOF"}), ActUnknown},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %s, want %s", name, c[0], c[1])
		}
	}
	if why := whyServiceFailed(reply(`{"ok":false,"output":"Job for bad.service failed.\n"}`, "")); why == nil || why.Error() != "Job for bad.service failed." {
		t.Errorf("why it failed: %v", why)
	}
}
