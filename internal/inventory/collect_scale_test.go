package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The collection loops' bounds (#480): the server stops paging at the
// process, byte, page and entry caps, and at a page that makes no
// progress, and marks the result truncated. The benchmarks time a
// collection at the caps through a fake agent:
//
//	scripts/task bench:inventory

// envAgent serves collect_env pages of perPage processes, each with
// vars variables of valueBytes, up to procs processes (0: endless), and
// one env file. It counts the calls.
type envAgent struct {
	procs, perPage, vars, valueBytes int
	calls                            atomic.Int64
}

func (a *envAgent) handle(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	a.calls.Add(1)
	var req struct {
		AfterPID int `json:"after_pid"`
	}
	_ = json.Unmarshal(pc.GetPayload(), &req)
	if pc.GetMethod() == envFilesMethod {
		return pluginResp(map[string]any{
			"files": []map[string]any{{"path": "/etc/environment", "kind": "environment", "variables": map[string]string{"PATH": "/usr/bin"}}},
			"done":  true, "next_offset": 1, "total": 1,
		})
	}
	value := strings.Repeat("v", a.valueBytes)
	procs := []EnvProcess{}
	pid := req.AfterPID
	for len(procs) < a.perPage && (a.procs == 0 || pid < a.procs) {
		pid++
		env := make(map[string]string, a.vars)
		for i := range a.vars {
			env[fmt.Sprintf("VAR_%03d", i)] = value
		}
		procs = append(procs, EnvProcess{PID: pid, Name: "p", Environment: env})
	}
	return pluginResp(map[string]any{
		"processes": procs, "next_after_pid": pid, "done": a.procs != 0 && pid >= a.procs,
	})
}

func collectWith(tb testing.TB, a *envAgent) (*Snapshot, *storage.EnvSnapshot) {
	tb.Helper()
	db, host := newInventoryTestDB(tb)
	host.AgentID = "agent-scale"
	svc := fakePluginAgent(tb, host.AgentID, a.handle)
	snap, err := CollectEnvironment(context.Background(), svc, db, host)
	if err != nil {
		tb.Fatalf("collect: %v", err)
	}
	stored, err := db.EnvSnapshots().Get(context.Background(), host.ID)
	if err != nil {
		tb.Fatal(err)
	}
	return snap, stored
}

func TestCollectEnvironmentStopsAtProcessCap(t *testing.T) {
	a := &envAgent{procs: envMaxProcesses + 500, perPage: envPageMaxItems, vars: 1, valueBytes: 1}
	snap, _ := collectWith(t, a)
	// Paging stops once 64 pages of 64 reach the process cap (4096).
	if snap.ProcessCount != envMaxProcesses || !snap.Truncated || snap.FileCount != 1 ||
		a.calls.Load() != envMaxProcesses/envPageMaxItems+1 {
		t.Fatalf("%d processes, truncated %v, %d files, %d calls", snap.ProcessCount, snap.Truncated, snap.FileCount, a.calls.Load())
	}
	// A short collection is complete.
	a = &envAgent{procs: 100, perPage: envPageMaxItems, vars: 1, valueBytes: 1}
	if snap, _ = collectWith(t, a); snap.ProcessCount != 100 || snap.Truncated || a.calls.Load() != 3 {
		t.Fatalf("%d processes, truncated %v, %d calls", snap.ProcessCount, snap.Truncated, a.calls.Load())
	}
}

// TestCollectEnvironmentStopsAtByteCap: an endless stream of full
// pages stops once the snapshot reaches 16 MiB; what is stored is at
// most the cap plus the page that crossed it and one page of files.
func TestCollectEnvironmentStopsAtByteCap(t *testing.T) {
	// 64 processes of 60 variables of 96 bytes: about 400 KB a page.
	a := &envAgent{perPage: envPageMaxItems, vars: 60, valueBytes: 96}
	snap, stored := collectWith(t, a)
	if !snap.Truncated || snap.ProcessCount >= envMaxProcesses || a.calls.Load() >= envMaxPages {
		t.Fatalf("%d processes, truncated %v, %d calls", snap.ProcessCount, snap.Truncated, a.calls.Load())
	}
	if n := len(stored.Payload); n < envMaxPayloadByte || n > envMaxPayloadByte+2*envPageMaxBytes {
		t.Fatalf("stored %d bytes; want the 16 MiB cap plus at most two pages", n)
	}
}

// TestCollectEnvironmentStopsWithoutProgress: a page with no process
// that does not advance (a collector that cannot fit one process, #511)
// ends the walk at once, truncated, instead of asking again.
func TestCollectEnvironmentStopsWithoutProgress(t *testing.T) {
	db, host := newInventoryTestDB(t)
	host.AgentID = "agent-stuck"
	var calls atomic.Int64
	svc := fakePluginAgent(t, host.AgentID, func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		calls.Add(1)
		if pc.GetMethod() == envFilesMethod {
			return pluginResp(map[string]any{"files": []any{}, "done": true})
		}
		return pluginResp(map[string]any{"processes": []any{}, "next_after_pid": 0, "done": false})
	})
	snap, err := CollectEnvironment(context.Background(), svc, db, host)
	if err != nil || !snap.Truncated || calls.Load() != 2 {
		t.Fatalf("truncated %v, %d calls, %v", snap.Truncated, calls.Load(), err)
	}
}

// historyAgent serves endless history pages of perPage entries.
func historyAgent(perPage, cmdBytes int, calls *atomic.Int64) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	cmd := strings.Repeat("x", cmdBytes)
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		n := calls.Add(1)
		entries := make([]historyEntry, perPage)
		for i := range entries {
			idx := int(n-1)*perPage + i
			entries[i] = historyEntry{User: "root", Shell: "bash", SourcePath: "/root/.bash_history", EntryIndex: idx, Command: fmt.Sprint(cmd, idx)}
		}
		return pluginResp(map[string]any{"entries": entries, "next_cursor": fmt.Sprint(n), "done": false})
	}
}

// BenchmarkCollectEnvironment collects a snapshot at the 16 MiB cap
// through a fake agent: the pages, the snapshot and its storage.
func BenchmarkCollectEnvironment(b *testing.B) {
	for b.Loop() {
		a := &envAgent{perPage: envPageMaxItems, vars: 60, valueBytes: 96}
		if snap, _ := collectWith(b, a); !snap.Truncated {
			b.Fatal("not truncated")
		}
	}
}

// BenchmarkCollectCommandHistory collects an endless history: the
// collection stops at historyMaxEntries (50 000) and stores them all.
func BenchmarkCollectCommandHistory(b *testing.B) {
	for b.Loop() {
		db, host := newInventoryTestDB(b)
		host.AgentID = "agent-hist"
		var calls atomic.Int64
		svc := fakePluginAgent(b, host.AgentID, historyAgent(historyPageMaxEntries, 60, &calls))
		n, err := CollectCommandHistory(context.Background(), svc, db, host)
		if err != nil || n != historyMaxEntries || calls.Load() != historyMaxEntries/historyPageMaxEntries {
			b.Fatalf("%d entries in %d calls, %v", n, calls.Load(), err)
		}
		if page, _ := db.CommandHistory().List(context.Background(), host.ID, storage.CommandHistoryFilter{Limit: 1}); page.Total != historyMaxEntries {
			b.Fatalf("stored %d", page.Total)
		}
	}
}
