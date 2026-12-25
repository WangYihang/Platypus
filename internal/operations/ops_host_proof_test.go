package operations

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestNewHomeProofToken(t *testing.T) {
	a, err := newHomeProofToken()
	if err != nil {
		t.Fatalf("newHomeProofToken: %v", err)
	}
	b, err := newHomeProofToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 43 {
		t.Fatalf("token length = %d; want 43 (32 bytes base64url without padding)", len(a))
	}
	if strings.ContainsAny(a, "=+/") {
		t.Fatalf("token %q is not raw base64url", a)
	}
	if a == b {
		t.Fatalf("two generated tokens matched: %q", a)
	}
}

func TestWriteHostControlProof_StableTokenRetryAndAutoHook(t *testing.T) {
	f := newFixture(t)
	host := f.hostA
	var mu sync.Mutex
	var requests []pluginWriteProofRequest
	var fail atomic.Bool
	svc := fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		pc := req.GetPluginCall()
		if pc.GetPluginId() != SysHomeProofPluginID || pc.GetMethod() != sysHomeProofMethod {
			return pluginError("unexpected plugin call")
		}
		var in pluginWriteProofRequest
		if err := json.Unmarshal(pc.GetPayload(), &in); err != nil {
			return pluginError("bad payload")
		}
		mu.Lock()
		requests = append(requests, in)
		mu.Unlock()
		if fail.Load() {
			return pluginError("write_proof: boom")
		}
		return pluginReply(map[string]any{"path": "/home/alice/.platypus/proof.json", "bytes_written": 120, "status": "written"})
	}, host.AgentID)
	calls := func() int { mu.Lock(); defer mu.Unlock(); return len(requests) }

	ctx := context.Background()
	first, err := writeHostControlProof(ctx, svc, f.db, host)
	if err != nil {
		t.Fatalf("write#1: %v", err)
	}
	if len(first.Token) != 43 || first.IssuedAt == "" || first.WrittenAt == "" ||
		first.Path != "/home/alice/.platypus/proof.json" || first.LastError != "" {
		t.Fatalf("first proof = %+v", first)
	}
	if _, err := time.Parse(time.RFC3339, first.IssuedAt); err != nil {
		t.Fatalf("issued_at %q: %v", first.IssuedAt, err)
	}
	second, err := writeHostControlProof(ctx, svc, f.db, host)
	if err != nil {
		t.Fatalf("write#2: %v", err)
	}
	if second.Token != first.Token || second.IssuedAt != first.IssuedAt {
		t.Fatalf("token/issued_at changed across writes: %+v -> %+v", first, second)
	}
	mu.Lock()
	for i, req := range requests {
		if req.Token != first.Token || req.IssuedAt != first.IssuedAt || req.WrittenAt == "" || req.HostID != host.ID {
			t.Errorf("request[%d] = %+v", i, req)
		}
	}
	mu.Unlock()
	if calls() != 2 {
		t.Fatalf("plugin calls = %d; want 2", calls())
	}

	// A failure records last_error and keeps the token; the next write
	// retries with the same token and clears it.
	fail.Store(true)
	failed, err := writeHostControlProof(ctx, svc, f.db, host)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("write#3 err = %v; want boom", err)
	}
	if failed.Token != first.Token || !strings.Contains(failed.LastError, "boom") {
		t.Fatalf("failed proof = %+v", failed)
	}
	stored, err := f.db.HostControlProofs().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Token != first.Token || !strings.Contains(stored.LastError, "boom") {
		t.Fatalf("stored failure = %+v", stored)
	}

	fail.Store(false)
	hooks := NewHostHooks(f.db, svc)
	hooks.WriteControlProof(t.Context(), host.AgentID, host.ProjectID)
	recovered, err := f.db.HostControlProofs().Get(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Token != first.Token || recovered.LastError != "" || recovered.WrittenAt == "" {
		t.Fatalf("after auto-hook retry = %+v", recovered)
	}
	if calls() != 4 {
		t.Fatalf("plugin calls after auto hook = %d; want 4", calls())
	}

	// Another project's id skips the write.
	hooks.WriteControlProof(t.Context(), host.AgentID, "other-project")
	if calls() != 4 {
		t.Fatalf("wrong-project auto hook called plugin: %d calls", calls())
	}
}

func TestInstallCronReboot_OnlyLinuxHostsOfTheProject(t *testing.T) {
	f := newFixture(t)
	var n atomic.Int32
	svc := fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		pc := req.GetPluginCall()
		if pc.GetPluginId() != SysCronRebootPluginID || pc.GetMethod() != sysCronRebootMethod {
			return pluginError("unexpected plugin call")
		}
		n.Add(1)
		return pluginReply(map[string]any{"status": "written", "path": "/etc/cron.d/platypus-agent"})
	}, f.hostA.AgentID)
	hooks := NewHostHooks(f.db, svc)
	hooks.InstallCronReboot(t.Context(), f.hostA.AgentID, "B")
	if n.Load() != 0 {
		t.Fatal("hook ran for another project's id")
	}
	hooks.InstallCronReboot(t.Context(), f.hostA.AgentID, f.hostA.ProjectID)
	if n.Load() != 1 {
		t.Fatalf("plugin calls = %d; want 1", n.Load())
	}
}
