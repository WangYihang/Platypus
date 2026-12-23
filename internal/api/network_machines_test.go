package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestREST_NetworkMachines(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin, viewer := seedUserForAPITest(t, db, "admin", user.RoleAdmin), seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	for _, q := range []string{`UPDATE hosts SET agent_id = 'agent-a', os = 'linux'`, `INSERT INTO host_addresses (host_id, address) VALUES ('` + host.ID + `', '52:54:00:00:00:01')`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	answer := &v2pb.NeighboursResponse{LeftOut: 3, Neighbours: []*v2pb.Neighbour{
		{Mac: "52:54:00:00:00:01", Address: "192.0.2.1", Interface: "eth0", AgeSeconds: 5},
		{Mac: "00:1B:21:00:00:02", Address: "192.0.2.2", Interface: "eth0", AgeSeconds: 60, Router: true},
		{Mac: "00:1b:21:00:00:02", Address: "fe80::2", Interface: "eth0", AgeSeconds: 90},
		{Mac: "02:00:00:00:00:03", Address: "192.0.2.3", Interface: "eth1", AgeSeconds: 7200},
		{Mac: "nonsense", Address: "192.0.2.4", Interface: "eth1"},
	}}
	calls := 0
	r := hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(fakeRPCAgent(t, "agent-a", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		calls++
		if req.GetNeighbours() == nil {
			return &v2pb.RpcResponse{Error: "unexpected"}
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Neighbours{Neighbours: answer}}
	})))
	base := "/api/v1/projects/" + proj.ID
	do := func(who *user.User, method, path string, body any, want int, out any) string {
		t.Helper()
		w := probeReqWithPath(r, method, base+path, mintSessionForTest(t, db, who), body)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s; want %d", method, path, w.Code, w.Body, want)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Body.String()
	}
	hostPath := "/hosts/" + host.ID

	// Off unless someone switched it on, also when asked for by hand.
	var list operations.NetworkMachines
	if do(viewer, "GET", "/network-machines", nil, 200, &list); list.Collecting || list.CanMark || list.Kept != 0 {
		t.Errorf("before: %+v", list)
	}
	if raw := do(admin, "POST", hostPath+"/neighbours/refresh", nil, 409, nil); !strings.Contains(raw, "switches it on") {
		t.Error(raw)
	}
	var policy operations.InventoryPolicyView
	if do(viewer, "GET", "/inventory/policy", nil, 200, &policy); policy.Collect["neighbours"] || !policy.Collect["environment"] {
		t.Errorf("default policy = %+v", policy.Collect)
	}
	// A client that does not know the kind leaves it off.
	if do(admin, "PUT", "/inventory/policy", map[string]any{"mode": "full"}, 200, &policy); policy.Collect["neighbours"] {
		t.Error("saving the policy switched it on")
	}
	do(admin, "PUT", "/inventory/policy", map[string]any{"mode": "full", "collect": map[string]bool{"neighbours": true}}, 200, nil)

	// The agent is asked only when it can answer.
	if raw := do(admin, "POST", hostPath+"/neighbours/refresh", nil, 409, nil); !strings.Contains(raw, "too old") || calls != 0 {
		t.Error(raw, calls)
	}
	if err := db.Hosts().SetAgentSupport(ctx, "agent-a", &plugincompat.Advertisement{Features: []string{plugincompat.FeatureNeighbours}}); err != nil {
		t.Fatal(err)
	}
	do(viewer, "POST", hostPath+"/neighbours/refresh", nil, 403, nil)
	var refreshed operations.AuditRefreshed
	if do(admin, "POST", hostPath+"/neighbours/refresh", nil, 200, &refreshed); refreshed.Items != 3 || !refreshed.Incomplete || len(refreshed.IncompleteReasons) != 2 {
		t.Fatalf("refreshed = %+v", refreshed)
	}
	var items operations.HostNeighbours
	if raw := do(viewer, "GET", hostPath+"/neighbours/items", nil, 200, &items); items.Total != 3 || items.Items[0].State != storage.MachineAgent ||
		items.Items[0].HostName != "alpha" || items.Items[1].MAC != "00:1b:21:00:00:02" || len(items.Items[1].Addresses) != 2 || !items.Items[1].Router ||
		items.Items[1].State != storage.MachineRouter || !items.Items[2].MadeUp || items.Items[2].State != storage.MachineUnknown {
		t.Errorf("items: %s", raw)
	}
	if do(viewer, "GET", hostPath+"/neighbours/items?q=192.0.2.3", nil, 200, &items); items.Total != 1 {
		t.Errorf("search finds %d", items.Total)
	}

	const machine = "/network-machines/02:00:00:00:00:03"
	mark := map[string]any{"expected": true, "note": " Printer "}
	do(viewer, "PUT", machine, mark, 403, nil)
	do(admin, "PUT", machine, mark, 204, nil)
	do(admin, "PUT", "/network-machines/02:00:00:00:00:99", mark, 404, nil)
	do(admin, "PUT", "/network-machines/nonsense", mark, 400, nil)
	do(admin, "PUT", machine, map[string]any{"expected": true, "note": strings.Repeat("x", 501)}, 400, nil)
	if raw := do(admin, "GET", "/network-machines?state=expected&q=printer", nil, 200, &list); len(list.Machines) != 1 || list.Machines[0].Note != "Printer" ||
		list.Machines[0].MarkedBy != "admin" || list.Machines[0].SeenByTotal != 1 || list.Machines[0].SeenBy[0].Name != "alpha" || !list.Collecting || !list.CanMark || list.Kept != 3 || list.Counts["agent"] != 0 {
		t.Errorf("expected: %s", raw)
	}
	do(admin, "PUT", machine, map[string]any{"expected": false, "note": "x"}, 204, nil)
	list = operations.NetworkMachines{}
	if raw := do(viewer, "GET", "/network-machines?sort=first_seen", nil, 200, &list); len(list.Machines) != 3 || list.Machines[0].Note+list.Machines[0].MarkedBy != "" || list.Machines[0].State != "no_agent" {
		t.Errorf("all: %s", raw)
	}
	for _, bad := range []string{"?state=nope", "?limit=ten", "?cursor=nope", "?sort=nope"} {
		do(viewer, "GET", "/network-machines"+bad, nil, 400, nil)
	}

	// Of a host in another project only that the server knows it, also to who may
	// see that project.
	far := seedHostForSecurityTest(t, db, seedProjectForAPITest(t, db, "secret-project", admin), "secret-host")
	if _, err := db.ExecContext(ctx, `INSERT INTO host_addresses (host_id, address) VALUES (?, '02:00:00:00:00:03'), (?, '192.0.2.3')`, far.ID, far.ID); err != nil {
		t.Fatal(err)
	}
	for _, who := range []*user.User{viewer, admin} {
		for _, path := range []string{"/network-machines?state=on_server", hostPath + "/neighbours/items?q=192.0.2.3"} {
			raw := do(who, "GET", path, nil, 200, nil)
			if !strings.Contains(raw, `"state":"on_server"`) || strings.Contains(raw, "secret") || strings.Contains(raw, far.ID) || strings.Contains(raw, far.ProjectID) {
				t.Errorf("%s %s: %s", who.Username, path, raw)
			}
		}
		list = operations.NetworkMachines{}
		if raw := do(who, "GET", "/network-machines?q=secret", nil, 200, &list); len(list.Machines) != 0 {
			t.Errorf("found by the name of the other host: %s", raw)
		}
	}

	// A container sees no card, and that is said.
	answer = &v2pb.NeighboursResponse{NoCard: true}
	if do(admin, "POST", hostPath+"/neighbours/refresh", nil, 200, &refreshed); refreshed.Items != 0 || !strings.Contains(strings.Join(refreshed.IncompleteReasons, ""), "no network card") {
		t.Errorf("container: %+v", refreshed)
	}
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET os = 'windows'`); err != nil {
		t.Fatal(err)
	}
	if raw := do(admin, "POST", hostPath+"/neighbours/refresh", nil, 501, nil); !strings.Contains(raw, "Linux only") {
		t.Error(raw)
	}
}
