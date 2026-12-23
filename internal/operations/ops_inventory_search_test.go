package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestSearchEnvironmentRedactsAndBounds(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedInventory(t, f, f.dbA)
	seedInventory(t, f, f.dbB) // another project: never searched from A

	search := func(role string, req EnvSearchRequest) *EnvSearchResult {
		t.Helper()
		req.Project = "A"
		res, err := f.svc.SearchEnvironment.Do(ctx, f.callers[role], &req)
		if err != nil {
			t.Fatalf("%s %+v: %v", role, req, err)
		}
		return res
	}
	res := search("operator", EnvSearchRequest{Name: "token"})
	if len(res.Matches) != 1 || res.Matches[0].Value != "raw-secret" || res.Matches[0].HostID != f.dbA.ID ||
		res.Matches[0].Hostname != f.dbA.Hostname || res.Matches[0].PID != 7 || res.HostsScanned != 1 {
		t.Fatalf("operator by name: %+v", res)
	}
	if res = search("operator", EnvSearchRequest{Value: "RAW-SECRET"}); len(res.Matches) != 1 {
		t.Fatalf("operator by value: %+v", res)
	}
	if res = search("operator", EnvSearchRequest{Name: "TOKEN", Exact: true}); len(res.Matches) != 0 {
		t.Fatalf("exact name matched a substring: %+v", res)
	}
	if res = search("operator", EnvSearchRequest{Source: "file"}); len(res.Matches) != 0 {
		t.Fatalf("source file: %+v", res)
	}
	// A viewer matches against masked values only: the value search
	// finds nothing, the name search shows the mask.
	if res = search("viewer", EnvSearchRequest{Value: "raw"}); len(res.Matches) != 0 || res.Redaction != inventory.RedactAll {
		t.Fatalf("viewer value probe: %+v", res)
	}
	if res = search("viewer", EnvSearchRequest{Name: "token"}); len(res.Matches) != 1 || res.Matches[0].Value != inventory.Mask {
		t.Fatalf("viewer by name: %+v", res)
	}
	// A masked policy hides the secret from value searches too.
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	if res = search("operator", EnvSearchRequest{Value: "raw-secret"}); len(res.Matches) != 0 || res.Redaction != inventory.RedactPolicy {
		t.Fatalf("masked value probe: %+v", res)
	}
	if res = search("operator", EnvSearchRequest{Limit: 1}); len(res.Matches) != 1 || !res.Truncated {
		t.Fatalf("limit: %+v", res)
	}
	exp, err := f.svc.ExportEnvironment.Do(ctx, f.callers["operator"], &EnvSearchRequest{Project: "A"})
	if err != nil || len(exp.Matches) != 2 || exp.Limit != storage.MaxSearchLimit || exp.Truncated {
		t.Fatalf("export: %+v %v", exp, err)
	}
	rest := *f.callers["operator"]
	rest.Origin = OriginREST
	for _, bad := range []EnvSearchRequest{{Project: "A", Source: "x"}, {Project: "A", Limit: storage.MaxSearchLimit + 1}} {
		if _, err := f.svc.SearchEnvironment.Do(ctx, &rest, &bad); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	// An MCP caller's limit is clamped to the search page bound instead.
	if res = search("operator", EnvSearchRequest{Limit: storage.MaxSearchLimit + 1}); res.Limit != searchPages.max {
		t.Fatalf("bounded limit = %d, want %d", res.Limit, searchPages.max)
	}
}

func TestSearchCommandHistoryWithholdsMaskedMatches(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedInventory(t, f, f.dbA)
	seedInventory(t, f, f.dbB)
	search := func(req HistorySearchRequest) *HistorySearchResult {
		t.Helper()
		req.Project = "A"
		res, err := f.svc.SearchCommandHistory.Do(ctx, f.callers["operator"], &req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := search(HistorySearchRequest{Query: "raw-secret"})
	if res.Total != 1 || len(res.Entries) != 1 || res.Entries[0].Hostname != f.dbA.Hostname || res.Redaction != inventory.RedactNone {
		t.Fatalf("full policy: %+v", res)
	}
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	// The query only matches the masked value: withheld.
	if res = search(HistorySearchRequest{Query: "raw-secret"}); res.Total != 0 || len(res.Entries) != 0 || res.Withheld != 1 {
		t.Fatalf("masked probe: %+v", res)
	}
	res = search(HistorySearchRequest{Query: "export"})
	if len(res.Entries) != 1 || strings.Contains(res.Entries[0].Command, "raw-secret") || res.Redaction != inventory.RedactPolicy {
		t.Fatalf("masked: %+v", res)
	}
	if _, err := f.svc.SearchCommandHistory.Do(ctx, f.callers["operator"], &HistorySearchRequest{Project: "A", SinceUnix: 5, UntilUnix: 4}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("since after until: %v", err)
	}
}

// A caller who may read the history but not environment values still
// gets commands masked by a masked policy.
func TestHistoryMaskedWithoutSecretsPermission(t *testing.T) {
	pol := &storage.InventoryPolicy{Mode: storage.InventoryModeMasked}
	if got := historyRedactor(pol).Command("export API_TOKEN=raw"); strings.Contains(got, "raw") {
		t.Fatalf("history redactor left %q", got)
	}
}

// TestEnvMatcherIn: a snapshot is only passed over when no name in it can
// match, whatever the case, and never for a name that JSON may escape.
func TestEnvMatcherIn(t *testing.T) {
	payload := []byte(`{"processes":[{"environment":[{"name":"Api_Token","value":"C:\\Temp\u003c1"},{"name":"A\u0026B","value":"y"}]}]}`)
	for _, tc := range []struct {
		req  EnvSearchRequest
		want bool
	}{
		{EnvSearchRequest{Name: "api_tok"}, true},
		{EnvSearchRequest{Name: "API_TOKEN", Exact: true}, true},
		{EnvSearchRequest{Name: "A&B"}, true},
		{EnvSearchRequest{Value: `c:\temp<1`}, true},
		{EnvSearchRequest{Value: "TEMP"}, true},
		{EnvSearchRequest{Name: "api_token", Value: "no-such-value"}, false},
		{EnvSearchRequest{Name: "NO_SUCH"}, false},
	} {
		if got := newEnvMatcher(&tc.req).in(payload); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.req, got, tc.want)
		}
	}
}

// TestUnescaped: what in() looks for as it is must be the same in JSON.
func TestUnescaped(t *testing.T) {
	for r := range rune(256) {
		raw, err := json.Marshal(string(r))
		if err != nil {
			t.Fatal(err)
		}
		if same := string(raw) == `"`+string(r)+`"`; unescaped.MatchString(string(r)) && !same {
			t.Errorf("%q is %s in JSON", r, raw)
		}
	}
}

// Exports in pages have the same rows and totals as whole ones.
func TestExportInPages(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := f.callers["operator"]
	seedInventory(t, f, f.dbA)
	var entries []*storage.CommandHistoryEntry
	for i := range 450 {
		entries = append(entries, &storage.CommandHistoryEntry{
			Username: "root", Shell: "bash", SourcePath: "/h", EntryIndex: int64(i), LineNo: int64(i), OccurredAtUnix: int64(i / 3), Command: fmt.Sprint("mysql --password=cmd", i),
		})
	}
	if _, err := f.db.CommandHistory().UpsertEntries(ctx, f.dbA.ID, "A", entries, 500); err != nil {
		t.Fatal(err)
	}
	for _, req := range []HistorySearchRequest{{}, {Limit: 201}, {Offset: 300}, {Offset: 1000}, {Query: "cmd44"}, {Query: "mysql", Limit: 10}} {
		req.Project = "A"
		whole, err := f.svc.ExportCommandHistory.Do(ctx, op, &req)
		if err != nil {
			t.Fatal(err)
		}
		got := []HistoryMatch{}
		req.Each = func(page []HistoryMatch) error {
			got = append(got, page...)
			newer := &storage.CommandHistoryEntry{Username: "late", Shell: "bash", SourcePath: "/h", OccurredAtUnix: 1000, Command: fmt.Sprint("late", len(got))}
			_, err := f.db.CommandHistory().UpsertEntries(ctx, f.dbA.ID, "A", []*storage.CommandHistoryEntry{newer}, 500)
			return err
		}
		res, err := f.svc.ExportCommandHistory.Do(ctx, op, &req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.ExecContext(ctx, `DELETE FROM host_command_history WHERE username = 'late'`); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, whole.Entries) {
			t.Errorf("%+v: %d entries; want %d", req.Limit, len(got), len(whole.Entries))
		}
		res.Entries = whole.Entries
		if !reflect.DeepEqual(res, whole) {
			t.Errorf("limit %d, offset %d, %q: total %d, withheld %d; want %d, %d", req.Limit, req.Offset, req.Query, res.Total, res.Withheld, whole.Total, whole.Withheld)
		}
	}

	for _, limit := range []int{0, 1} {
		req := EnvSearchRequest{Project: "A", Limit: limit}
		whole, err := f.svc.ExportEnvironment.Do(ctx, op, &req)
		if err != nil {
			t.Fatal(err)
		}
		got := []EnvMatch{}
		req.Each = func(page []EnvMatch) error { got = append(got, page...); return nil }
		res, err := f.svc.ExportEnvironment.Do(ctx, op, &req)
		if err != nil || !reflect.DeepEqual(got, whole.Matches) || res.Truncated != whole.Truncated || res.HostsScanned != whole.HostsScanned {
			t.Errorf("environment, limit %d: %d rows, %+v, %v; want %d", limit, len(got), res, err, len(whole.Matches))
		}
	}
}
