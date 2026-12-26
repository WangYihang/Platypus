package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestTopologyV1_EmptyProjectStillEmitsServerNode pins the contract
// the redesign locked in: the snapshot must always include a "self"
// node even when no hosts have enrolled yet. A blank graph
// reads to operators as "the UI is broken" — they expect at least
// the controller they're talking to to show up.
func TestTopologyV1_EmptyProjectStillEmitsServerNode(t *testing.T) {
	a := newAgentRouteFixture(t, "topology-empty")
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewTopologyHandler(a.DB)
	RegisterV1TopologyRoutes(r, h, a.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()

	// The fixture seeds one host under project a.ProjectID. To
	// exercise the "empty" case make a fresh project that has no
	// rows and hit topology against it.
	emptyProj := seedProjectForAPITest(t, a.DB, "topology-empty-proj",
		seedUserForAPITest(t, a.DB, "topology-empty-admin", user.RoleAdmin))
	url := srv.URL + "/api/v1/projects/" + emptyProj.ID + "/topology"
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d; want 200", resp.StatusCode)
	}
	var got struct {
		Machines []map[string]any `json:"machines"`
		Nodes    []map[string]any `json:"mesh_nodes"`
		Links    []map[string]any `json:"links"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Nodes) != 1 {
		t.Fatalf("mesh_nodes = %+v; want 1 (self)", got.Nodes)
	}
	if got.Nodes[0]["kind"] != "self" {
		t.Errorf("kind = %v; want \"self\"", got.Nodes[0]["kind"])
	}
	if len(got.Machines) != 0 {
		t.Errorf("machines = %+v; want 0", got.Machines)
	}
}

// A connected agent shows as a machine, an agent node and a link to the
// server.
func TestTopologyV1_LiveAgentAddsNodeAndLink(t *testing.T) {
	a := newAgentRouteFixture(t, "topology-live-agent")

	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewTopologyHandler(a.DB)
	RegisterV1TopologyRoutes(r, h, a.RBAC)
	srv := httptest.NewServer(r)
	defer srv.Close()

	// Seed a live session for this host so the machine compound's
	// Sessions slice has at least one diamond. The fixture already
	// inserted the host row; look it up so the FK to hosts.id holds.
	host, err := a.DB.Hosts().GetByAgentID(context.Background(), a.AgentID)
	if err != nil {
		t.Fatalf("lookup host: %v", err)
	}
	if err := a.DB.Hosts().Approve(context.Background(), host.ID, "", "", time.Now()); err != nil {
		t.Fatalf("approve host: %v", err)
	}
	latency := int64(12)
	if err := a.DB.Hosts().TouchLastSeen(context.Background(), a.AgentID, time.Now(), &latency); err != nil {
		t.Fatalf("store latency: %v", err)
	}
	if err := a.DB.Sessions().Insert(context.Background(), &storage.Session{
		ID:          "s-topology-live",
		ProjectID:   a.ProjectID,
		HostID:      host.ID,
		ConnectedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	usage := storage.HostUsage{At: time.Now(), Disks: map[string]float64{"/": 40, "/data": 94}}
	usage.Values[storage.UsageCPU] = &storage.UsageValue{Avg: 0, Max: 40}
	if err := a.DB.HostUsage().Insert(context.Background(), storage.UsageMinutes, []storage.UsageRow{{HostID: host.ID, HostUsage: usage}}); err != nil {
		t.Fatalf("seed usage: %v", err)
	}

	url := srv.URL + "/api/v1/projects/" + a.ProjectID + "/topology"
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d; want 200", resp.StatusCode)
	}
	var got struct {
		Machines []struct {
			HostID         string `json:"host_id"`
			Online         bool   `json:"online"`
			ApprovalStatus string `json:"approval_status"`
			Usage          map[string]any
		} `json:"machines"`
		Nodes []struct {
			NodeID string `json:"node_id"`
			Kind   string `json:"kind"`
		} `json:"mesh_nodes"`
		Links []struct {
			A     string `json:"a"`
			B     string `json:"b"`
			Up    bool   `json:"up"`
			RTTNs int64  `json:"rtt_ns"`
		} `json:"links"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Machines) != 1 {
		t.Fatalf("machines = %+v; want 1", got.Machines)
	}
	if m := got.Machines[0]; !m.Online || m.ApprovalStatus != "approved" {
		t.Errorf("machine = %+v; want it online and approved", m)
	}
	// No use is a value, and what was not measured is absent.
	delete(got.Machines[0].Usage, "at")
	if u := got.Machines[0].Usage; !reflect.DeepEqual(u, map[string]any{"cpu": 0.0, "disk": 94.0, "disk_mount": "/data"}) {
		t.Errorf("usage = %v", u)
	}
	// mesh_nodes contains "self" plus the live agent — order is not
	// guaranteed.
	hasSelf := false
	hasAgent := false
	for _, n := range got.Nodes {
		if n.Kind == "self" {
			hasSelf = true
		}
		if n.Kind == "agent" {
			hasAgent = true
		}
	}
	if !hasSelf || !hasAgent {
		t.Errorf("mesh_nodes = %+v; want both self and agent", got.Nodes)
	}
	if len(got.Links) != 1 || !got.Links[0].Up || got.Links[0].RTTNs != 12e6 {
		t.Errorf("links = %+v; want one up link with 12 ms", got.Links)
	}
}

// Each host is at the one that its connection goes through, also those that
// went offline with it.
func TestLinkedHosts(t *testing.T) {
	host := func(agent string) *storage.Host { return &storage.Host{ID: "h-" + agent, AgentID: agent} }
	res := &operations.TopologyResult{
		Hosts:   []*storage.Host{host("a"), host("b"), host("gone"), host("behind-gone"), host("off"), {ID: "never-enrolled"}},
		Linked:  map[string]bool{"a": true, "b": true},
		Through: map[string]string{"b": "a", "behind-gone": "gone"},
	}
	var got []string
	for _, h := range linkedHosts(res) {
		got = append(got, h.AgentID)
	}
	if want := []string{"a", "b", "gone", "behind-gone"}; !slices.Equal(got, want) {
		t.Errorf("linked %v, want %v", got, want)
	}
}

func TestTopologyV1_ThroughAnotherHost(t *testing.T) {
	a := newAgentRouteFixture(t, "topology-through")
	ctx := t.Context()
	near, err := a.DB.Hosts().GetByAgentID(ctx, a.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	far, err := a.DB.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: a.ProjectID, MachineID: "m-far", Fingerprint: "fp-far", Hostname: "far", OS: "linux", SeenAt: time.Now().UTC(), AgentID: "agent-far",
	})
	if err != nil {
		t.Fatal(err)
	}
	for id, next := range map[string]string{a.AgentID: "", "agent-far": a.AgentID} {
		if err := a.DB.Hosts().TouchLastSeen(ctx, id, time.Now(), nil); err != nil {
			t.Fatal(err)
		}
		if err := a.DB.Relay().SetReported(ctx, id, storage.RelayReport{Next: next}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{near.ID, far.ID} {
		if err := a.DB.Hosts().Approve(ctx, id, "", "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1TopologyRoutes(r, NewTopologyHandler(a.DB), a.RBAC)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+a.ProjectID+"/topology", nil)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var got topologySnapshot
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	ways := map[string]string{}
	for _, l := range got.Links {
		ways[l.B] = l.A
	}
	if want := map[string]string{agentNodeID(a.AgentID): "server", agentNodeID("agent-far"): agentNodeID(a.AgentID)}; !reflect.DeepEqual(ways, want) {
		t.Errorf("links %v, want %v", ways, want)
	}
}

// TestTopologyV1_PendingHostHasNoLink: a host that waits for approval is in
// the snapshot, says so, and is connected to nothing.
func TestTopologyV1_PendingHostHasNoLink(t *testing.T) {
	a := newAgentRouteFixture(t, "topology-pending")
	host, err := a.DB.Hosts().GetByAgentID(context.Background(), a.AgentID)
	if err != nil {
		t.Fatalf("lookup host: %v", err)
	}
	if host.ApprovalStatus != storage.HostApprovalPending {
		t.Fatalf("fixture host is %q; want pending", host.ApprovalStatus)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1TopologyRoutes(r, NewTopologyHandler(a.DB), a.RBAC)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+a.ProjectID+"/topology", nil)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var got topologySnapshot
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Machines) != 1 || got.Machines[0].Online || got.Machines[0].ApprovalStatus != "pending" {
		t.Errorf("machines = %+v; want one, pending and not online", got.Machines)
	}
	if len(got.Links) != 0 {
		t.Errorf("links = %+v; want none", got.Links)
	}
}

// TestTopologyV1_Traffic: the rates begin with the second question, and a
// quiet link is not listed.
func TestTopologyV1_Traffic(t *testing.T) {
	a := newAgentRouteFixture(t, "topology-traffic")
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1TopologyRoutes(r, NewTopologyHandler(a.DB).WithAgentLinks(core.NewAgentLinkService(), nil), a.RBAC)
	for i, known := range []bool{false, true} {
		if i > 0 {
			time.Sleep(2100 * time.Millisecond)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+a.ProjectID+"/topology/traffic", nil)
		req.Header.Set("Authorization", "Bearer "+a.Token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if want := fmt.Sprintf(`{"known":%v,"links":[]}`, known); w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("answer %d: %d %s; want %s", i+1, w.Code, w.Body, want)
		}
	}
}

// Each link of the time says which way it took: the web reads it from "way".
func TestTopologyV1_History(t *testing.T) {
	a := newAgentRouteFixture(t, "topology-history")
	ctx := t.Context()
	host, err := a.DB.Hosts().GetByAgentID(ctx, a.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DB.Hosts().Approve(ctx, host.ID, "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 5, 1, 3, 0, 0, 0, time.UTC)
	insert := func(id string, minute int) {
		if err := a.DB.Sessions().Insert(ctx, &storage.Session{ID: id, ProjectID: a.ProjectID, HostID: host.ID, ConnectedAt: start.Add(time.Duration(minute) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	insert("before", -30)
	insert("inside", 10)
	insert("after", 90)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1TopologyRoutes(r, NewTopologyHandler(a.DB), a.RBAC)
	get := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+a.ProjectID+"/topology/history?"+query, nil)
		req.Header.Set("Authorization", "Bearer "+a.Token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	var got topologyHistory
	if err := json.Unmarshal(get("from=2026-05-01T03:00:00Z&to=2026-05-01T04:00:00Z").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Links) != 2 {
		t.Fatalf("links %+v, want the one from before and the one inside", got.Links)
	}
	if l := got.Links[0]; l.Way != "unknown" || l.Start != "2026-05-01T02:30:00Z" || l.End != "2026-05-01T03:10:00Z" {
		t.Errorf("first link %+v", l)
	}
	if l := got.Links[1]; l.End != "" || l.HostID != host.ID {
		t.Errorf("second link %+v", l)
	}
	for _, bad := range []string{"from=yesterday", "from=0100-01-01T00:00:00Z", "from=2026-05-01T04:00:00Z&to=2026-05-01T03:00:00Z"} {
		if w := get(bad); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, w.Code)
		}
	}
}

// The answer has every host, and the web UI asks for it again as they change.
func TestTopologyV1_IsCompressed(t *testing.T) {
	a := newAgentRouteFixture(t, "topology-gzip")
	for i := range 20 {
		seedHost(t, a.DB, a.ProjectID, fmt.Sprintf("agent-gz-%d", i), storage.HostApprovalApproved)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1TopologyRoutes(r, NewTopologyHandler(a.DB), a.RBAC)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+a.ProjectID+"/topology", nil)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("%d, Content-Encoding %q", w.Code, w.Header().Get("Content-Encoding"))
	}
}
