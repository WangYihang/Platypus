package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestREST_DiskSpace(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := t.Context()
	admin, viewer := seedUserForAPITest(t, db, "admin", user.RoleAdmin), seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-a", host.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.Hosts().SetAgentSupport(ctx, "agent-a", &plugincompat.Advertisement{Features: []string{plugincompat.FeatureDiskSpace}}); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	links := core.NewAgentLinkService()
	links.Register("agent-a", diskSpaceSession(t, ended))
	srv := httptest.NewServer(hostsRouterWithHandler(t, db, NewHostsHandler(db).WithAgentLinks(links)))
	t.Cleanup(srv.Close)
	do := func(ctx context.Context, who *user.User, method, path, body string, want int) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, method, srv.URL+"/api/v1/projects/"+proj.ID+"/hosts/"+host.ID+"/disk-space"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+mintSessionForTest(t, db, who))
		req.Header.Set("Content-Type", "application/json")
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		if res.StatusCode != want {
			raw, _ := io.ReadAll(res.Body)
			t.Fatalf("%s %s: %d %s, want %d", method, path, res.StatusCode, raw, want)
		}
		return res
	}
	do(ctx, viewer, "GET", "", "", 403)
	do(ctx, viewer, "POST", "/search", "no json", 403)
	do(ctx, admin, "POST", "/search", "{}", 400)
	do(ctx, admin, "POST", "/search", `{"mountpoint":"/busy"}`, 409)
	do(ctx, admin, "GET", "?mountpoint=/", "", 404)

	// Each line arrives when it is written.
	res := do(ctx, admin, "POST", "/search", `{"mountpoint":"/"}`, 200)
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-ndjson") {
		t.Errorf("content type %s", ct)
	}
	var first, last diskSpaceEvent
	lines := json.NewDecoder(res.Body)
	if err := lines.Decode(&first); err != nil || first.Progress == nil || first.Progress.Files != 3 {
		t.Fatalf("first line = %+v, %v", first, err)
	}
	if err := lines.Decode(&last); err != nil || last.Result == nil || last.Result.Tree.Bytes != 600 || lines.More() {
		t.Fatalf("last line = %+v, %v", last, err)
	}
	var stored operations.HostDiskSpace
	if err := json.NewDecoder(do(ctx, admin, "GET", "?mountpoint=/", "", 200).Body).Decode(&stored); err != nil || stored.Result.DurationMs != 1500 {
		t.Errorf("stored = %+v, %v", stored, err)
	}

	// An error after the first line is a line.
	lines = json.NewDecoder(do(ctx, admin, "POST", "/search", `{"mountpoint":"/broken"}`, 200).Body)
	var failed diskSpaceEvent
	if err := lines.Decode(&first); err != nil {
		t.Fatal(err)
	}
	if err := lines.Decode(&failed); err != nil || failed.Error != "read error" || failed.Code != "upstream" {
		t.Errorf("failed = %+v, %v", failed, err)
	}

	// Closing the request ends the search on the host.
	cut, cancel := context.WithCancel(ctx)
	do(cut, admin, "POST", "/search", `{"mountpoint":"/slow"}`, 200)
	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the search goes on")
	}
}

// diskSpaceSession is a link to an agent; ended is closed when the search of
// /slow was cancelled.
func diskSpaceSession(t *testing.T, ended chan struct{}) *link.Session {
	t.Helper()
	agentConn, serverConn := net.Pipe()
	accepted := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(agentConn)
		if err != nil {
			t.Errorf("agent session: %v", err)
		}
		accepted <- s
	}()
	sess, err := link.NewClientSession(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	agent := <-accepted
	t.Cleanup(func() { sess.Close(); agent.Close() })
	serve := func(hdr *v2pb.StreamHeader, s io.ReadWriteCloser) {
		defer s.Close()
		var req v2pb.DiskSpaceRequest
		_ = proto.Unmarshal(hdr.Metadata, &req)
		if req.Mountpoint == "/busy" {
			_ = link.WriteFrame(s, &v2pb.DiskSpaceReply{Error: "busy"})
			return
		}
		_ = link.WriteFrame(s, &v2pb.DiskSpaceReply{Progress: &v2pb.DiskSpaceProgress{Files: 3}})
		switch req.Mountpoint {
		case "/":
			_ = link.WriteFrame(s, &v2pb.DiskSpaceReply{Result: &v2pb.DiskSpaceResult{DurationMs: 1500, Tree: &v2pb.DiskSpaceEntry{Name: "/", Bytes: 600}}})
		case "/slow":
			_, _ = io.Copy(io.Discard, s)
			close(ended)
		default:
			_ = link.WriteFrame(s, &v2pb.DiskSpaceReply{Error: "failed", Message: "read error"})
		}
	}
	go func() {
		for {
			hdr, s, err := agent.Accept()
			if err != nil {
				return
			}
			go serve(hdr, s)
		}
	}()
	return sess
}
