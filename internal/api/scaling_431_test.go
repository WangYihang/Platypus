package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// registerFakeDispatchAgent wires one live link.Session for agentID
// whose RPC handler sleeps `delay` then echoes an Exec stdout, so a
// fan-out of N agents takes ~delay wall-clock if parallel, N*delay if
// serial.
func registerFakeDispatchAgent(t *testing.T, svc *core.AgentLinkService, agentID string, delay time.Duration) {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session %s: %v", agentID, err)
			return
		}
		serverCh <- s
	}()
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session %s: %v", agentID, err)
	}
	peer := <-serverCh
	svc.Register(agentID, agentSess)

	go func() {
		for {
			hdr, stream, err := peer.Accept()
			if err != nil {
				return
			}
			if hdr.Type != v2pb.StreamType_STREAM_TYPE_RPC {
				_ = stream.Close()
				continue
			}
			go func(s io.ReadWriteCloser) {
				defer func() { _ = s.Close() }()
				var req v2pb.RpcRequest
				if err := link.ReadFrame(s, &req); err != nil {
					return
				}
				time.Sleep(delay)
				_ = link.WriteFrame(s, &v2pb.RpcResponse{
					Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{
						Stdout: []byte("ran on " + agentID),
					}},
				})
			}(stream)
		}
	}()
	t.Cleanup(func() {
		_ = agentSess.Close()
		_ = peer.Close()
	})
}

// TestSessionsV2_Dispatch_FanOutParallel proves group dispatch fans out
// concurrently: with many fake agents each taking `delay`, the whole
// batch finishes in roughly one `delay`, not N*delay (#431).
func TestSessionsV2_Dispatch_FanOutParallel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cache := optoken.NewCache(64, 30*time.Second)
	rbac := NewRBAC(db, NewTokenVerifier(db, cache))
	svc := core.NewAgentLinkService()
	h := NewSessionsV2Handler(db, svc)
	r := gin.New()
	RegisterV1ProjectSessionsRoutes(r, h, rbac)

	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)

	const (
		n     = 20
		delay = 120 * time.Millisecond
	)
	for i := 0; i < n; i++ {
		sid := fmt.Sprintf("s-%d", i)
		host, sess := seedSessionRow(t, db, proj, sid, false)
		if err := db.Sessions().SetGroupDispatch(context.Background(), sess.ID, true); err != nil {
			t.Fatalf("group dispatch: %v", err)
		}
		registerFakeDispatchAgent(t, svc, host.AgentID, delay)
	}

	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	start := time.Now()
	w := probeReqWithPath(r, "POST", "/api/v1/projects/"+proj.ID+"/dispatch", tok,
		map[string]any{"command": "id", "timeout": 5})
	elapsed := time.Since(start)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	var resp struct {
		Count   int                `json:"count"`
		Results []dispatchV2Result `json:"results"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Count != n || len(resp.Results) != n {
		t.Fatalf("count=%d results=%d; want %d", resp.Count, len(resp.Results), n)
	}
	for _, res := range resp.Results {
		if res.Error != "" || res.Output == "" {
			t.Fatalf("result carried an error / empty output: %+v", res)
		}
	}
	// Serial would be n*delay = 2.4s. Parallel is ~1 delay; allow
	// generous slack for CI scheduling but stay well under the sum.
	if elapsed >= n*delay/2 {
		t.Fatalf("dispatch took %v; expected ~%v (parallel), not ~%v (serial)",
			elapsed, delay, n*delay)
	}
}

// TestSessionsV2_Dispatch_OneHostQuery is a lightweight guard that the
// dispatch path still returns correct per-session results when some
// sessions are not group-dispatch and some agents are offline, using
// the single-host-query resolution (#431).
func TestSessionsV2_Dispatch_MixedEligibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cache := optoken.NewCache(64, 30*time.Second)
	rbac := NewRBAC(db, NewTokenVerifier(db, cache))
	svc := core.NewAgentLinkService()
	h := NewSessionsV2Handler(db, svc)
	r := gin.New()
	RegisterV1ProjectSessionsRoutes(r, h, rbac)

	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)

	// Eligible: group dispatch on + agent live.
	hostA, sessA := seedSessionRow(t, db, proj, "s-on", false)
	_ = db.Sessions().SetGroupDispatch(context.Background(), sessA.ID, true)
	registerFakeDispatchAgent(t, svc, hostA.AgentID, 0)

	// group_dispatch off -> skipped entirely.
	_, sessB := seedSessionRow(t, db, proj, "s-off", false)
	_ = db.Sessions().SetGroupDispatch(context.Background(), sessB.ID, false)
	_ = sessB

	// group_dispatch on but agent not registered -> dropped (audit tail).
	_, sessC := seedSessionRow(t, db, proj, "s-zombie", false)
	_ = db.Sessions().SetGroupDispatch(context.Background(), sessC.ID, true)

	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	w := probeReqWithPath(r, "POST", "/api/v1/projects/"+proj.ID+"/dispatch", tok,
		map[string]any{"command": "id", "timeout": 5})
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Count   int                `json:"count"`
		Results []dispatchV2Result `json:"results"`
	}
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if resp.Count != 1 || len(resp.Results) != 1 || resp.Results[0].SessionHash != "s-on" {
		t.Fatalf("expected only the eligible live session; got %+v", resp.Results)
	}
}
