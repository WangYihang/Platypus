package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

var (
	webContainer = strings.Repeat("a", 64)
	dbContainer  = strings.Repeat("b", 64)
)

// netAgent answers list_listeners as sys-net-linux 1.1.0 does, in two
// pages.
func netAgent(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
	type m = map[string]any
	pc := req.GetPluginCall()
	if pc.GetPluginId() != "com.platypus.sys-net-linux" || pc.GetMethod() != "list_listeners" {
		return pluginError("unexpected call")
	}
	owner := func(pid int, name, unit, container string, args ...string) []m {
		return []m{{"pid": pid, "ppid": 1, "name": name, "user": "root", "exe": "/usr/bin/" + name, "args": args, "unit": unit, "containerId": container}}
	}
	var page struct{ Offset int }
	_ = json.Unmarshal(pc.GetPayload(), &page)
	reply := m{"ownersSupported": true, "unreadableProcesses": 3, "totalCount": 4}
	if page.Offset == 0 {
		reply["hasMore"] = true
		reply["listeners"] = []m{
			{"proto": "tcp", "localAddr": "0.0.0.0", "localPort": 8080, "user": "root", "processes": 1, "owners": owner(7, "docker-proxy", "docker.service", "", "docker-proxy")},
			{"proto": "tcp", "localAddr": "127.0.0.1", "localPort": 5432, "user": "root", "processes": 4, "owners": owner(8, "postgres", "", dbContainer, "postgres")},
		}
	} else {
		reply["listeners"] = []m{
			{"proto": "tcp", "localAddr": "10.0.0.7", "localPort": 9000, "user": "ann", "processes": 1, "owners": owner(9, "app", "app.service", "", "app", "--token", "hunter2", "--port=9000")},
			{"proto": "udp", "localAddr": "0.0.0.0", "localPort": 68, "user": "root", "processes": 0, "owners": []m{}},
		}
	}
	return pluginReply(reply)
}

func seedPublished(t *testing.T, f *fixture, h *storage.Host) {
	t.Helper()
	web := &storage.Container{Runtime: "docker", ID: webContainer, Name: "web", State: "running"}
	web.Ports = []storage.ContainerPort{{HostIP: "0.0.0.0", HostPort: 8080, ContainerPort: 80, Protocol: "tcp"}}
	old := &storage.Container{Runtime: "docker", ID: strings.Repeat("c", 64), Name: "old", State: "exited"}
	old.Ports = web.Ports
	payload, _ := json.Marshal(&containers.Audit{})
	if err := f.db.Containers().Save(context.Background(), &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, ContentHash: "h", Payload: payload,
	}, []*storage.Container{old, web, {Runtime: "docker", ID: dbContainer, Name: "db", State: "running"}}, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func listenerLines(r *HostListeners) string {
	var out []string
	for _, l := range r.Listeners {
		line := fmt.Sprintf("%d/%s %s %s", l.Port, l.Protocol, l.Exposure, l.User)
		for _, o := range l.Owners {
			line += fmt.Sprintf(" [%s|%s|%s|%s]", o.Name, o.Unit, o.ContainerName, o.Command)
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func TestListHostListeners(t *testing.T) {
	f := newFixture(t)
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, netAgent, f.dbA.AgentID)})
	ctx := context.Background()
	seedPublished(t, f, f.dbA)
	ask := func(c *Caller, req HostListenersRequest) (*HostListeners, error) {
		req.HostTarget = HostTarget{Host: f.dbA.ID}
		return f.svc.ListHostListeners.Do(ctx, c, &req)
	}
	got, err := ask(f.callers["operator"], HostListenersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := `68/udp any root
5432/tcp loopback root [postgres||db|postgres]
8080/tcp any root [docker-proxy|docker.service|web|docker-proxy]
9000/tcp address ann [app|app.service||app --token hunter2 --port=9000]`
	if lines := listenerLines(got); lines != want {
		t.Errorf("listeners:\n%s\nwant\n%s", lines, want)
	}
	if got.Total != 4 || got.Incomplete || !got.OwnersSupported || got.UnreadableProcesses != 3 || got.Redaction != inventory.RedactNone {
		t.Errorf("head = %+v", got)
	}

	if got, err = ask(f.callers["operator"], HostListenersRequest{Port: 9000}); err != nil || got.Total != 1 {
		t.Errorf("one port: %+v, %v", got, err)
	}
	if got, err = ask(f.callers["operator"], HostListenersRequest{Exposure: "any"}); err != nil || got.Total != 2 {
		t.Errorf("exposure any: %+v, %v", got, err)
	}
	if _, err = ask(f.callers["operator"], HostListenersRequest{Exposure: "world"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("bad exposure: %v", err)
	}
	// A host answers as if it were not there without the permission.
	if _, err = ask(f.callers["viewer"], HostListenersRequest{}); KindOf(err) != apierror.CodeNotFound || KindOf(f.call("exec", f.callers["viewer"], f.dbA)) != apierror.CodeNotFound {
		t.Errorf("viewer: %v; want the answer to other calls that need more", err)
	}

	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	got, err = ask(f.callers["operator"], HostListenersRequest{Port: 9000})
	if err != nil || got.Listeners[0].Owners[0].Command != "app --token [redacted] --port=9000" || got.Redaction != inventory.RedactPolicy || got.MaskedValues != 1 {
		t.Errorf("masked policy: %s, %+v, %v", listenerLines(got), got, err)
	}
}

// TestListHostListeners_OldPlugin: sys-net-linux 1.0.1 has a row for each
// socket and no owners.
func TestListHostListeners_OldPlugin(t *testing.T) {
	type m = map[string]any
	row := m{"proto": "tcp6", "localAddr": "0:0:0:0:0:0:0:0", "localPort": 80}
	f := newFixture(t)
	f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		return pluginReply(m{"listeners": []m{row, row}, "totalCount": 2})
	}, f.dbA.AgentID)})
	got, err := f.svc.ListHostListeners.Do(context.Background(), f.callers["operator"], &HostListenersRequest{HostTarget: HostTarget{Host: f.dbA.ID}})
	if err != nil || listenerLines(got) != "80/tcp any " || got.OwnersSupported || got.Incomplete {
		t.Errorf("%+v, %v", got, err)
	}
}
