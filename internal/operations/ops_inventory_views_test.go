package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// seedLargeInventory stores a snapshot with one process of nvars
// variables (V000…, one of them a long value) and one env file, and
// nhist history entries (one of them a long command).
func seedLargeInventory(t *testing.T, f *fixture, h *storage.Host, nvars, nhist int) {
	t.Helper()
	ctx := context.Background()
	env := map[string]string{"API_TOKEN": "raw-secret"}
	for i := range nvars - 1 {
		env[fmt.Sprintf("V%03d", i)] = "v"
	}
	env["V000"] = strings.Repeat("é", 400) // 800 bytes
	snap := inventory.Snapshot{
		CollectedAtUnix: 5, ProcessCount: 1, FileCount: 1, VariableCount: nvars + 1,
		Processes: []inventory.EnvProcess{{
			PID: 7, PPID: 1, User: "root", Name: "app", Executable: "/usr/bin/app",
			Cmdline: []string{"app", "--token=abc", strings.Repeat("x", 600)}, Environment: env,
		}},
		Files: []inventory.EnvFile{{Path: "/etc/environment", Kind: "environment", Variables: map[string]string{"TZ": "UTC"}}},
	}
	payload, _ := json.Marshal(snap)
	if err := f.db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 6, Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
	entries := make([]*storage.CommandHistoryEntry, nhist)
	for i := range entries {
		entries[i] = &storage.CommandHistoryEntry{SourcePath: "/root/.bash_history", EntryIndex: int64(i), OccurredAtUnix: int64(1000 + i), Command: fmt.Sprintf("echo %d", i)}
	}
	entries[nhist-1].Command = "export API_TOKEN=raw-secret " + strings.Repeat("y", 2000)
	if _, err := f.db.CommandHistory().UpsertEntries(ctx, h.ID, h.ProjectID, entries, 10); err != nil {
		t.Fatal(err)
	}
}

func masking(c *Caller) *Caller {
	m := *c
	m.MaskInventoryValues = true
	return &m
}

func TestEnvironmentSummaryHasNoValues(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	req := &HostEnvironmentSummaryRequest{HostTarget: HostTarget{Host: f.dbA.ID}}
	// No snapshot yet.
	if res, err := f.svc.GetHostEnvironmentSummary.Do(ctx, f.callers["operator"], req); err != nil || res.Collected || res.Processes == nil {
		t.Fatalf("empty summary: %+v %v", res, err)
	}
	seedLargeInventory(t, f, f.dbA, 10, 3)
	for _, role := range []string{"viewer", "operator"} {
		res, err := f.svc.GetHostEnvironmentSummary.Do(ctx, f.callers[role], req)
		if err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		raw, _ := json.Marshal(res)
		if strings.Contains(string(raw), "raw-secret") || !res.Collected || res.ProcessCount != 1 || len(res.Processes) != 1 ||
			res.Processes[0].EnvVarCount != 10 || len(res.Files) != 1 || res.Files[0].VarCount != 1 {
			t.Fatalf("%s summary: %s", role, raw)
		}
		p := res.Processes[0]
		if !p.CmdlineTruncated || len(p.Cmdline) != MaxSummaryCmdlineBytes || p.Executable != "/usr/bin/app" {
			t.Fatalf("%s: process %+v", role, p)
		}
	}
	// A masked policy masks command lines for every caller, also one
	// that may not see values (it used to get them unmasked).
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*Caller{f.callers["viewer"], f.callers["operator"], masking(f.callers["operator"])} {
		res, err := f.svc.GetHostEnvironmentSummary.Do(ctx, c, req)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(res.Processes[0].Cmdline, "abc") || !strings.Contains(res.Processes[0].Cmdline, "--token="+inventory.Mask) {
			t.Fatalf("%s cmdline under masked policy: %q", c.UserID, res.Processes[0].Cmdline)
		}
	}
	// REST gets every row and whole command lines.
	rest := *f.callers["operator"]
	rest.Origin = OriginREST
	res, err := f.svc.GetHostEnvironmentSummary.Do(ctx, &rest, req)
	if err != nil || res.Processes[0].CmdlineTruncated {
		t.Fatalf("REST summary: %+v %v", res, err)
	}
}

func TestListHostEnvVariablesPagesAndMasks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedLargeInventory(t, f, f.dbA, 260, 3)
	list := func(c *Caller, req HostEnvVariablesRequest) *HostEnvVariablesResult {
		t.Helper()
		req.HostTarget = HostTarget{Host: f.dbA.ID}
		res, err := f.svc.ListHostEnvVariables.Do(ctx, c, &req)
		if err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		return res
	}
	op := f.callers["operator"]
	// 260 process variables (API_TOKEN, V000…V258) plus TZ.
	res := list(op, HostEnvVariablesRequest{})
	if len(res.Variables) != envVarPages.def || res.Total != 261 || res.NextCursor != "100" || res.Redaction != inventory.RedactNone {
		t.Fatalf("first page: %d vars, total %d, next %q, redaction %s", len(res.Variables), res.Total, res.NextCursor, res.Redaction)
	}
	if v := res.Variables[0]; v.Name != "API_TOKEN" || v.Value != "raw-secret" {
		t.Fatalf("operator sees %+v", v)
	}
	if v := res.Variables[1]; v.Name != "V000" || !v.ValueTruncated || len(v.Value) > MaxInventoryValueBytes || !strings.HasPrefix(v.Value, "é") {
		t.Fatalf("long value: %+v (%d bytes)", v, len(v.Value))
	}
	// Cursor round trip, then the last page has no cursor.
	seen := map[string]bool{}
	cursor := ""
	for pages := 0; ; pages++ {
		res = list(op, HostEnvVariablesRequest{Cursor: cursor, Limit: 1000})
		for _, v := range res.Variables {
			if seen[v.Source+v.Name] {
				t.Fatalf("%s listed twice", v.Name)
			}
			seen[v.Source+v.Name] = true
		}
		if len(res.Variables) > envVarPages.max {
			t.Fatalf("page of %d", len(res.Variables))
		}
		if cursor = res.NextCursor; cursor == "" {
			break
		}
	}
	if len(seen) != 261 || res.Variables[len(res.Variables)-1].Name != "TZ" {
		t.Fatalf("listed %d variables, last %+v", len(seen), res.Variables[len(res.Variables)-1])
	}
	// Filters.
	if res = list(op, HostEnvVariablesRequest{Name: "token"}); res.Total != 1 || res.NextCursor != "" {
		t.Fatalf("name filter: %+v", res)
	}
	if res = list(op, HostEnvVariablesRequest{Source: "file"}); res.Total != 1 || res.Variables[0].Path != "/etc/environment" {
		t.Fatalf("source filter: %+v", res)
	}
	if _, err := f.svc.ListHostEnvVariables.Do(ctx, op, &HostEnvVariablesRequest{HostTarget: HostTarget{Host: f.dbA.ID}, Cursor: "x"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("bad cursor: %v", err)
	}
	// The MCP default hides values from the operator too; a viewer
	// never sees them.
	for _, c := range []*Caller{masking(op), f.callers["viewer"]} {
		res = list(c, HostEnvVariablesRequest{Name: "token"})
		if res.Variables[0].Value != inventory.Mask || res.Redaction != inventory.RedactAll || res.ValuesHiddenByMCP != c.MaskInventoryValues {
			t.Fatalf("%s: %+v", c.UserID, res)
		}
	}
	// A value search cannot probe masked values.
	sr, err := f.svc.SearchEnvironment.Do(ctx, masking(op), &EnvSearchRequest{Project: "A", Value: "raw"})
	if err != nil || len(sr.Matches) != 0 || !sr.ValuesHiddenByMCP || sr.Redaction != inventory.RedactAll {
		t.Fatalf("masked value search: %+v %v", sr, err)
	}
}

func TestSearchEnvironmentCursor(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedLargeInventory(t, f, f.dbA, 250, 3)
	op := f.callers["operator"]
	var names []string
	cursor := ""
	for {
		res, err := f.svc.SearchEnvironment.Do(ctx, op, &EnvSearchRequest{Project: "A", Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Matches) > searchPages.def {
			t.Fatalf("page of %d", len(res.Matches))
		}
		for _, m := range res.Matches {
			names = append(names, m.Name)
		}
		if res.Truncated != (res.NextCursor != "") {
			t.Fatalf("truncated %v with cursor %q", res.Truncated, res.NextCursor)
		}
		if cursor = res.NextCursor; cursor == "" {
			break
		}
	}
	if len(names) != 251 {
		t.Fatalf("searched %d variables", len(names))
	}
	// REST pages the same way, with whole values.
	rest := *op
	rest.Origin = OriginREST
	res, err := f.svc.SearchEnvironment.Do(ctx, &rest, &EnvSearchRequest{Project: "A"})
	if err != nil || len(res.Matches) != DefaultSearchLimit || res.NextCursor == "" || res.Matches[1].ValueTruncated {
		t.Fatalf("REST search: %d matches, cursor %q, %v", len(res.Matches), res.NextCursor, err)
	}
}

func TestCommandHistoryBounded(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedLargeInventory(t, f, f.dbA, 2, 260)
	op := f.callers["operator"]
	target := HostTarget{Host: f.dbA.ID}
	res, err := f.svc.ListCommandHistory.Do(ctx, op, &CommandHistoryRequest{HostTarget: target})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != historyPages.def || res.Total != 260 || res.NextCursor != "50" {
		t.Fatalf("default page: %d entries, total %d, next %q", len(res.Entries), res.Total, res.NextCursor)
	}
	// Newest first: the long command is cut, the rest whole.
	if e := res.Entries[0]; !e.Truncated || len(e.Command) != MaxHistoryCommandBytes || res.Entries[1].Truncated {
		t.Fatalf("long command: truncated=%v len=%d", e.Truncated, len(e.Command))
	}
	res, err = f.svc.ListCommandHistory.Do(ctx, op, &CommandHistoryRequest{HostTarget: target, Limit: 1000, Cursor: "200"})
	if err != nil || len(res.Entries) != 60 || res.NextCursor != "" || res.Offset != 200 {
		t.Fatalf("last page: %d entries, next %q, %v", len(res.Entries), res.NextCursor, err)
	}
	res, err = f.svc.ListCommandHistory.Do(ctx, op, &CommandHistoryRequest{HostTarget: target, Limit: 1000})
	if err != nil || len(res.Entries) != historyPages.max || res.NextCursor != "200" {
		t.Fatalf("clamped page: %d entries, next %q, %v", len(res.Entries), res.NextCursor, err)
	}
	// REST is unchanged: whole commands, no cursor.
	rest := *op
	rest.Origin = OriginREST
	res, err = f.svc.ListCommandHistory.Do(ctx, &rest, &CommandHistoryRequest{HostTarget: target, Limit: 300})
	if err != nil || len(res.Entries) != 260 || res.Entries[0].Truncated || len(res.Entries[0].Command) < 2000 || res.NextCursor != "" {
		t.Fatalf("REST history: %d entries, %v", len(res.Entries), err)
	}

	sr, err := f.svc.SearchCommandHistory.Do(ctx, op, &HistorySearchRequest{Project: "A", Limit: 5000})
	if err != nil || len(sr.Entries) != searchPages.max || sr.NextCursor != "200" || !sr.Entries[0].Truncated {
		t.Fatalf("search: %d entries, next %q, %v", len(sr.Entries), sr.NextCursor, err)
	}
	sr, err = f.svc.SearchCommandHistory.Do(ctx, op, &HistorySearchRequest{Project: "A", Cursor: sr.NextCursor})
	if err != nil || len(sr.Entries) != 60 || sr.NextCursor != "" || sr.Entries[0].Truncated {
		t.Fatalf("search last page: %d entries, next %q, %v", len(sr.Entries), sr.NextCursor, err)
	}
}

// TestProcessSummaryKeepsCollectorCut: a command line the collector
// could not collect in full (#511, #521) reads as truncated for every
// caller, REST included, which gets whole command lines otherwise.
func TestProcessSummaryKeepsCollectorCut(t *testing.T) {
	p := inventory.EnvProcess{PID: 2, Name: "sleep", Cmdline: []string{"sleep", "aaa"}, CmdlineTruncated: true}
	for _, bounded := range []bool{false, true} {
		if s := processSummary(p, bounded); !s.CmdlineTruncated || s.Cmdline != "sleep aaa" {
			t.Fatalf("bounded=%v: %+v", bounded, s)
		}
	}
	p.CmdlineTruncated = false
	if s := processSummary(p, false); s.CmdlineTruncated {
		t.Fatalf("untouched process reads as truncated: %+v", s)
	}
}
