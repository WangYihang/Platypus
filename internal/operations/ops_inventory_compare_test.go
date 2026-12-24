package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// hostIDs are the two hosts of a fixture's project.
func (f *fixture) hostIDs(project string) []string {
	if project == "A" {
		return []string{f.hostA.ID, f.dbA.ID}
	}
	return []string{f.hostB.ID, f.dbB.ID}
}

// compare compares the two hosts of project A.
func (f *fixture) compare(t *testing.T, role, section string, change ...func(*CompareHostsRequest)) *Comparison {
	t.Helper()
	req := &CompareHostsRequest{Project: "A", Section: section, HostIDs: f.hostIDs("A")}
	for _, ch := range change {
		ch(req)
	}
	res, err := f.svc.CompareHosts.Do(context.Background(), f.callers[role], req)
	if err != nil {
		t.Fatalf("%s compares %s: %v", role, section, err)
	}
	return res
}

func (f *fixture) saveEnv(t *testing.T, h *storage.Host, at int64, snap inventory.Snapshot) {
	t.Helper()
	payload, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.EnvSnapshots().Save(context.Background(), &storage.EnvSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, UpdatedAtUnix: at, Payload: payload,
	}); err != nil {
		t.Fatal(err)
	}
}

func proc(pid int, name, cmdline string, env map[string]string) inventory.EnvProcess {
	return inventory.EnvProcess{PID: pid, User: "app", Name: name, Cmdline: strings.Fields(cmdline), Environment: env}
}

// statuses is "group/name=status" of every row, in order.
func statuses(res *Comparison) string {
	var out []string
	for _, r := range res.Rows {
		name := r.Name
		if r.Group != "" {
			name = r.Group + "/" + name
		}
		out = append(out, name+"="+string(r.Status))
	}
	return strings.Join(out, " ")
}

func wantStatuses(t *testing.T, what string, res *Comparison, want ...string) {
	t.Helper()
	if got := statuses(res); got != strings.Join(want, " ") {
		t.Errorf("%s:\n got %s\nwant %s", what, got, strings.Join(want, " "))
	}
}

func seedComparison(t *testing.T, f *fixture) {
	t.Helper()
	f.saveEnv(t, f.hostA, 100, inventory.Snapshot{
		Processes: []inventory.EnvProcess{
			{PID: 2, Name: "kthreadd"}, {PID: 9, PPID: 2, Name: "kworker/0:1"},
			proc(10, "app", "app --port 80", map[string]string{"API_TOKEN": "s3cret-a", "LANG": "C", "MODE": "blue", "ONLY_A": "1"}),
			proc(11, "app", "app --port 80", map[string]string{"LANG": "C"}),
			proc(12, "cron", "cron", map[string]string{"LANG": "C"}),
			{PID: 13, Name: "locked", EnvironmentError: "permission denied"},
		},
		Files: []inventory.EnvFile{{Path: "/etc/environment", Variables: map[string]string{"PATH": "/bin"}}, {Path: "/home/x/.profile", Variables: map[string]string{"X": "1"}}},
	})
	f.saveEnv(t, f.dbA, 900, inventory.Snapshot{
		Processes: []inventory.EnvProcess{
			proc(70, "app", "app --port 81", map[string]string{"API_TOKEN": "s3cret-b", "LANG": "C", "MODE": "green"}),
			proc(71, "locked", "locked", map[string]string{"LANG": "C"}),
		},
		Files: []inventory.EnvFile{{Path: "/etc/default/x", Variables: map[string]string{"Y": "1"}}},
	})
}

func TestCompareEnvironment(t *testing.T) {
	f := newFixture(t)
	seedComparison(t, f)
	res := f.compare(t, "operator", "environment")
	wantStatuses(t, "operator", res,
		"app/API_TOKEN=different", "app/MODE=different",
		"/etc/default/x/Y=missing", "/etc/environment/PATH=missing", "app/ONLY_A=missing",
		// The agent does not run as root: it may not have been able to read it.
		"/home/x/.profile/X=unknown",
		// cron does not run on the other host, and here the variables of
		// locked cannot be read.
		"cron/LANG=unknown", "locked/LANG=unknown",
		"app/LANG=same")
	// LANG is of both processes of that name, MODE of one.
	if last, mode := res.Rows[len(res.Rows)-1].Cells, res.Rows[1].Cells; last[0].Count != 2 || last[1].Count != 0 || mode[0].Count != 0 {
		t.Errorf("LANG = %+v, MODE = %+v", last, mode)
	}
	if h := res.Hosts; len(h) != 2 || h[0].HostID != f.hostA.ID || h[0].CollectedAtUnix != 100 || h[1].CollectedAtUnix != 900 || !h[1].Collected {
		t.Errorf("hosts = %+v", h)
	}
	if res.Counts[inventory.CompareMissing] != 3 || res.Counts[inventory.CompareHidden] != 0 {
		t.Errorf("counts = %v", res.Counts)
	}
}

// A caller who may not see a value learns nothing about it from a
// comparison: neither that two are the same nor that they differ.
func TestCompareDoesNotLeakMaskedValues(t *testing.T) {
	f := newFixture(t)
	seedComparison(t, f)
	app := func(r *CompareHostsRequest) { r.Query = "APP" }
	hidden := []string{"app/API_TOKEN=hidden", "app/LANG=hidden", "app/MODE=hidden", "app/ONLY_A=hidden"}
	res := f.compare(t, "viewer", "environment", app)
	wantStatuses(t, "viewer", res, hidden...)
	// Nor from the filters, the counts or a row on its own.
	if res.Counts[inventory.CompareHidden] != 4 || res.Counts[inventory.CompareDifferent]+res.Counts[inventory.CompareMissing]+res.Counts[inventory.CompareSame] != 0 {
		t.Errorf("viewer: counts = %v", res.Counts)
	}
	for _, st := range []string{"different", "missing", "same", "unknown"} {
		wantStatuses(t, "viewer, "+st, f.compare(t, "viewer", "environment", app, func(r *CompareHostsRequest) { r.Status = []string{st} }))
	}
	wantStatuses(t, "search for a value", f.compare(t, "operator", "environment", func(r *CompareHostsRequest) { r.Query = "s3cret" }))
	wantStatuses(t, "one row", f.compare(t, "viewer", "environment", func(r *CompareHostsRequest) {
		r.Row = encodeCompareKey(inventory.CompareKey{Kind: "process", Group: "app", Name: "API_TOKEN"})
	}), "app/API_TOKEN=hidden")
	if raw, _ := json.Marshal(res); strings.Contains(string(raw), "s3cret") || strings.Contains(string(raw), "blue") || res.Redaction != inventory.RedactAll {
		t.Errorf("viewer: %s", raw)
	}
	mcp := masking(f.callers["operator"])
	res, err := f.svc.CompareHosts.Do(context.Background(), mcp, &CompareHostsRequest{Project: "A", Section: "environment", HostIDs: f.hostIDs("A"), Query: "app"})
	if err != nil || !res.ValuesHiddenByMCP {
		t.Fatalf("mcp: %+v, %v", res, err)
	}
	wantStatuses(t, "MCP without the flag", res, hidden...)

	// A masked policy of one host is enough to keep a value out.
	if err := f.db.InventoryPolicies().Put(context.Background(), &storage.InventoryPolicy{
		ProjectID: "A", HostID: f.dbA.ID, Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1,
	}); err != nil {
		t.Fatal(err)
	}
	res = f.compare(t, "operator", "environment", app)
	wantStatuses(t, "masked policy", res, "app/MODE=different", "app/ONLY_A=missing", "app/API_TOKEN=hidden", "app/LANG=same")
	if raw, _ := json.Marshal(res); strings.Contains(string(raw), "s3cret-b") {
		t.Errorf("masked policy: %s", raw)
	}
}

// An export has the masks of the page, for every caller who has them.
func TestCompareExportHidesMaskedValues(t *testing.T) {
	f := newFixture(t)
	seedComparison(t, f)
	export := func(c *Caller) *Comparison {
		t.Helper()
		res, err := f.svc.ExportHostComparison.Do(context.Background(), c, &CompareHostsRequest{Project: "A", Section: "environment", HostIDs: f.hostIDs("A"), Query: "app"})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for name, c := range map[string]*Caller{"viewer": f.callers["viewer"], "masking": masking(f.callers["operator"])} {
		res := export(c)
		wantStatuses(t, name, res, "app/API_TOKEN=hidden", "app/LANG=hidden", "app/MODE=hidden", "app/ONLY_A=hidden")
		raw, _ := json.Marshal(res)
		for _, secret := range []string{"s3cret", "blue", "green"} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("%s: %q in %s", name, secret, raw)
			}
		}
		if !res.Rows[0].Cells[0].Masked || res.Counts[inventory.CompareHidden] != 4 {
			t.Errorf("%s: %+v, %v", name, res.Rows[0], res.Counts)
		}
	}
	// Who may see them gets them whole.
	if raw, _ := json.Marshal(export(f.callers["operator"])); !strings.Contains(string(raw), "s3cret-a") {
		t.Errorf("operator: %s", raw)
	}
	// A masked policy of one host masks its values only.
	if err := f.db.InventoryPolicies().Put(context.Background(), &storage.InventoryPolicy{
		ProjectID: "A", HostID: f.dbA.ID, Mode: storage.InventoryModeMasked, UpdatedAtUnix: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(export(f.callers["operator"])); strings.Contains(string(raw), "s3cret-b") {
		t.Errorf("masked policy: %s", raw)
	}
}

func TestComparisonsWaitForAPlace(t *testing.T) {
	f := newFixture(t)
	defer func(d time.Duration) { placeWait = d }(placeWait)
	placeWait = time.Minute
	// A section whose hosts take until the request is cancelled.
	started := make(chan struct{}, maxComparisons)
	compareSections["slow"] = compareSection{authz.InventoryRead, func(_ *Service, ctx context.Context, _ *inventory.Redactor, _ *storage.Host) (*compareSide, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	defer delete(compareSections, "slow")
	do := func(ctx context.Context, op *Op[CompareHostsRequest, Comparison], section string) error {
		c := *f.callers["operator"]
		_, err := op.Do(ctx, &c, &CompareHostsRequest{Project: "A", Section: section, HostIDs: f.hostIDs("A")})
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, maxComparisons)
	for i := range maxComparisons {
		go func() {
			ended <- do(ctx, []*Op[CompareHostsRequest, Comparison]{f.svc.CompareHosts, f.svc.ExportHostComparison}[i%2], "slow")
		}()
	}
	for range maxComparisons {
		<-started
	}

	// Every place is taken: one that waits gives up with its request, or
	// when it took too long.
	gone, leave := context.WithCancel(context.Background())
	leave()
	if err := do(gone, f.svc.CompareHosts, "facts"); err == nil {
		t.Error("a cancelled request ran")
	}
	placeWait = 10 * time.Millisecond
	for _, op := range []*Op[CompareHostsRequest, Comparison]{f.svc.CompareHosts, f.svc.ExportHostComparison} {
		if err := do(context.Background(), op, "facts"); KindOf(err) != apierror.CodeUnavailable || !strings.Contains(err.Error(), "try again") {
			t.Errorf("busy: %v", err)
		}
	}
	// What is refused anyway does not wait.
	if err := do(context.Background(), f.svc.CompareHosts, "x"); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("invalid: %v", err)
	}

	// One that waits gets the place of one that is cancelled.
	placeWait = time.Minute
	waiting := make(chan error, 1)
	go func() { waiting <- do(context.Background(), f.svc.CompareHosts, "facts") }()
	select {
	case err := <-waiting:
		t.Fatalf("did not wait: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	if err := <-waiting; err != nil {
		t.Errorf("waited: %v", err)
	}
	for range maxComparisons {
		if err := <-ended; err == nil {
			t.Error("a cancelled comparison ended without an error")
		}
	}
	if n := len(f.svc.comparing.taken); n != 0 {
		t.Errorf("%d places still taken", n)
	}
}

func TestCompareProcesses(t *testing.T) {
	f := newFixture(t)
	seedComparison(t, f)
	res := f.compare(t, "viewer", "processes")
	// Kernel threads are left out.
	wantStatuses(t, "processes", res, "app=different", "locked=different", "cron=missing")
	if c := res.Rows[0].Cells[0]; c.Count != 2 || len(c.Values) != 1 || c.Values[0] != "app: app --port 80" {
		t.Errorf("app = %+v", c)
	}
}

// What a snapshot does not cover is not missing, and a host without one
// does not count.
func TestCompareSaysWhatIsNotKnown(t *testing.T) {
	f := newFixture(t)
	lang := map[string]string{"LANG": "C"}
	f.saveEnv(t, f.hostA, 1, inventory.Snapshot{Processes: []inventory.EnvProcess{proc(1, "app", "app", lang), proc(2, "cron", "cron", lang)}})
	res := f.compare(t, "viewer", "processes")
	wantStatuses(t, "one host collected", res, "app=unknown", "cron=unknown")
	if h := res.Hosts[1]; h.Collected || h.CollectedAtUnix != 0 || res.Rows[0].Cells[1].State != inventory.CompareNotKnown {
		t.Errorf("host = %+v, cell %+v", h, res.Rows[0].Cells[1])
	}
	f.saveEnv(t, f.dbA, 1, inventory.Snapshot{Truncated: true, Errors: []string{"too many"}, Processes: []inventory.EnvProcess{proc(1, "app", "app -x", lang)}})
	for _, section := range []string{"processes", "environment"} {
		if res = f.compare(t, "operator", section); res.Counts[inventory.CompareMissing] != 0 || res.Counts[inventory.CompareDifferent] != 0 ||
			!res.Hosts[1].Incomplete || len(res.Hosts[1].Notes) != 1 {
			t.Errorf("truncated %s: %s, %+v", section, statuses(res), res.Hosts[1])
		}
	}
}

func TestCompareSSH(t *testing.T) {
	f := newFixture(t)
	save := func(h *storage.Host, source string, settings ...sshaudit.EffectiveSetting) {
		t.Helper()
		payload, _ := json.Marshal(&sshaudit.Audit{Config: sshaudit.Config{
			Effective: sshaudit.Effective{Source: source, Settings: settings}, EffectiveRoot: sshaudit.Effective{Source: source},
		}})
		if err := f.db.SSHAudits().Save(context.Background(), &storage.HostSnapshot{HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: 5, UpdatedAtUnix: 5, Payload: payload},
			nil, func(storage.SharedKeys) []*storage.AuditFinding { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set := func(k, v, origin string) sshaudit.EffectiveSetting {
		return sshaudit.EffectiveSetting{Keyword: k, Value: v, Origin: origin}
	}
	save(f.hostA, sshaudit.SourceSSHD, set("ciphers", "aes", "sshd"), set("forcecommand", "run a", "sshd"), set("port", "22", "sshd"), set("x11forwarding", "no", "sshd"))
	save(f.dbA, sshaudit.SourceSSHD, set("forcecommand", "run b", "sshd"), set("port", "2222", "sshd"), set("x11forwarding", "no", "sshd"))
	wantStatuses(t, "operator", f.compare(t, "operator", "ssh"),
		"any user/forcecommand=different", "any user/port=different", "any user/ciphers=missing", "any user/x11forwarding=same")
	wantStatuses(t, "viewer", f.compare(t, "viewer", "ssh"),
		"any user/port=different", "any user/ciphers=missing", "any user/forcecommand=hidden", "any user/x11forwarding=same")

	// Settings worked out from the files lack the algorithms, and have
	// defaults that are only assumed.
	save(f.dbA, sshaudit.SourceDerived, set("port", "2222", "config"), set("x11forwarding", "yes", "default"))
	res := f.compare(t, "operator", "ssh")
	wantStatuses(t, "derived", res, "any user/port=different", "any user/ciphers=unknown", "any user/forcecommand=unknown", "any user/x11forwarding=unknown")
	if !res.Hosts[1].Incomplete || res.Hosts[0].Incomplete {
		t.Errorf("hosts = %+v", res.Hosts)
	}
	save(f.dbA, "none")
	if res = f.compare(t, "operator", "ssh"); res.Hosts[1].Collected || len(res.Hosts[1].Notes) != 1 || res.Counts[inventory.CompareUnknown] != 4 {
		t.Errorf("no settings: %+v, %v", res.Hosts[1], res.Counts)
	}
}

func TestCompareFactsAndTags(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.db.HostAnnotations().SetTag(ctx, f.hostA.ID, "A", "env", "prod", "u", 1); err != nil {
		t.Fatal(err)
	}
	if err := f.db.HostAnnotations().SetTag(ctx, f.dbA.ID, "A", "env", "dev", "u", 1); err != nil {
		t.Fatal(err)
	}
	if err := f.db.HostAnnotations().SetTag(ctx, f.dbA.ID, "A", "role", "", "u", 1); err != nil {
		t.Fatal(err)
	}
	wantStatuses(t, "tags", f.compare(t, "viewer", "tags"), "env=different", "role=missing")
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET num_cpu = 4, mem_total_bytes = CASE WHEN id = ? THEN 8589934592 ELSE 8589930000 END`, f.hostA.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET arch = 'arm64' WHERE id = ?`, f.hostA.ID); err != nil {
		t.Fatal(err)
	}
	wantStatuses(t, "facts", f.compare(t, "viewer", "facts"),
		"Architecture=unknown", "Operating system=same", "CPU cores=same", "Memory=same")
}

func TestComparePages(t *testing.T) {
	f := newFixture(t)
	rest := *f.callers["operator"]
	rest.Origin = OriginREST
	f.callers["rest"] = &rest
	vars := func(value string, n int) map[string]string {
		out := map[string]string{}
		for i := range n {
			out[fmt.Sprintf("V%03d", i)] = value
		}
		return out
	}
	long := strings.Repeat("é", 3000)
	f.saveEnv(t, f.hostA, 1, inventory.Snapshot{Processes: []inventory.EnvProcess{proc(1, "app", "app", vars(long+"a", 120))}})
	f.saveEnv(t, f.dbA, 1, inventory.Snapshot{Processes: []inventory.EnvProcess{proc(1, "app", "app", vars(long+"b", 110))}})

	walk := func(role string, change func(*CompareHostsRequest)) (names []string, pages int) {
		t.Helper()
		cursor := ""
		for {
			res := f.compare(t, role, "environment", change, func(r *CompareHostsRequest) { r.Cursor = cursor })
			pages++
			for _, r := range res.Rows {
				names = append(names, r.Name)
				// The values differ after the cut.
				if c := r.Cells[0]; !c.ValueTruncated || len(c.Values[0]) > comparePage.valueBytes {
					t.Fatalf("%s: value of %d bytes, truncated %v", r.Name, len(c.Values[0]), c.ValueTruncated)
				}
			}
			if res.Counts[inventory.CompareDifferent] != 110 || res.Counts[inventory.CompareMissing] != 10 {
				t.Fatalf("counts = %v", res.Counts)
			}
			if cursor = res.NextCursor; cursor == "" {
				return names, pages
			}
		}
	}
	all := func(*CompareHostsRequest) {}
	names, pages := walk("rest", all)
	if len(names) != 120 || pages != 3 || names[0] != "V000" || names[119] != "V119" {
		t.Errorf("%d rows on %d pages: %v", len(names), pages, names)
	}
	if names, pages = walk("rest", func(r *CompareHostsRequest) { r.Status = []string{"missing"}; r.Limit = "4" }); len(names) != 10 || pages != 3 || names[0] != "V110" {
		t.Errorf("missing: %d rows on %d pages: %v", len(names), pages, names)
	}
	// A page that is full of bytes ends early, and nothing is skipped.
	defer func(b compareBounds) { comparePage = b }(comparePage)
	comparePage.bytes = 10_000
	if names, pages = walk("rest", all); len(names) != 120 || pages < 40 {
		t.Errorf("bytes: %d rows on %d pages", len(names), pages)
	}
	// A row that is cut can be had whole, but not over MCP.
	for role, whole := range map[string]bool{"rest": true, "operator": false} {
		cutRow := f.compare(t, "rest", "environment").Rows[1]
		res := f.compare(t, role, "environment", func(r *CompareHostsRequest) { r.Row = cutRow.Key })
		if len(res.Rows) != 1 || res.Rows[0].Name != "V001" || (res.Rows[0].Cells[1].Values[0] == long+"b") != whole {
			t.Errorf("%s: row %q = %d rows", role, cutRow.Key, len(res.Rows))
		}
	}
	// An export has whole values.
	exp, err := f.svc.ExportHostComparison.Do(context.Background(), &rest, &CompareHostsRequest{Project: "A", Section: "environment", HostIDs: f.hostIDs("A")})
	if err != nil || len(exp.Rows) != 120 || exp.Rows[0].Cells[0].Values[0] != long+"a" || exp.NextCursor != "" {
		t.Errorf("export: %v", err)
	}
}

func TestCompareRequests(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b := f.hostA.ID, f.dbA.ID
	do := func(role string, req CompareHostsRequest) apierror.Code {
		req.Project = "A"
		_, err := f.svc.CompareHosts.Do(ctx, f.callers[role], &req)
		if err == nil {
			return ""
		}
		return KindOf(err)
	}
	many := make([]string, MaxCompareHosts+1)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	for name, tc := range map[string]struct {
		req  CompareHostsRequest
		want apierror.Code
	}{
		"one host":        {CompareHostsRequest{Section: "facts", HostIDs: []string{a}}, apierror.CodeInvalidArgument},
		"one host twice":  {CompareHostsRequest{Section: "facts", HostIDs: []string{a, a}}, apierror.CodeInvalidArgument},
		"too many":        {CompareHostsRequest{Section: "facts", HostIDs: many}, apierror.CodeInvalidArgument},
		"another project": {CompareHostsRequest{Section: "facts", HostIDs: []string{a, f.dbB.ID}}, apierror.CodeNotFound},
		"section":         {CompareHostsRequest{Section: "x", HostIDs: []string{a, b}}, apierror.CodeInvalidArgument},
		"status":          {CompareHostsRequest{Section: "facts", HostIDs: []string{a, b}, Status: []string{"x"}}, apierror.CodeInvalidArgument},
		"row":             {CompareHostsRequest{Section: "facts", HostIDs: []string{a, b}, Row: "x"}, apierror.CodeInvalidArgument},
		"cursor":          {CompareHostsRequest{Section: "facts", HostIDs: []string{a, b}, ListPage: ListPage{Cursor: "x"}}, apierror.CodeInvalidArgument},
	} {
		if got := do("operator", tc.req); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	// The lists need what the host's views of them need.
	for _, section := range []string{"packages", "services", "listeners"} {
		req := CompareHostsRequest{Section: section, HostIDs: []string{a, b}}
		if got := do("viewer", req); got != apierror.CodeForbidden {
			t.Errorf("viewer compares %s: %v", section, got)
		}
		if got := do("operator", req); got != "" {
			t.Errorf("operator compares %s: %v", section, got)
		}
	}
	if err := f.db.Hosts().Archive(ctx, b, "u-global-admin", "", f.svc.now()); err != nil {
		t.Fatal(err)
	}
	if got := do("operator", CompareHostsRequest{Section: "facts", HostIDs: []string{a, b}}); got != apierror.CodeNotFound {
		t.Errorf("archived: %v", got)
	}
}

func TestReadHostListsAndCompare(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	links := fakeAgents(t, func(agentID string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		web := agentID == f.hostA.AgentID
		pc := req.GetPluginCall()
		var ask struct{ Offset int }
		_ = json.Unmarshal(pc.GetPayload(), &ask)
		type m = map[string]any
		switch pc.GetPluginId() + "/" + pc.GetMethod() {
		case "com.platypus.sys-pkg-linux/list_installed":
			if web {
				return pluginReply(m{"backend": "apt", "packages": []m{{"name": "bash", "version": "5.2", "arch": "amd64"}, {"name": "vim", "version": "9"}}})
			}
			return pluginReply(m{"backend": "apt", "truncated_at": 7000, "packages": []m{{"name": "bash", "version": "5.1"}}})
		case "com.platypus.sys-systemd-linux/list_units":
			if !web {
				return pluginError("plugin_not_installed")
			}
			units := []m{{"name": "ssh.service", "load": "loaded", "active": "active", "sub": "running"}, {"name": "x.service", "load": "not-found", "active": "inactive", "sub": "dead"}}
			return pluginReply(m{"units": units[ask.Offset : ask.Offset+1], "totalCount": 2, "hasMore": ask.Offset == 0})
		case "com.platypus.sys-net-linux/list_listeners":
			return pluginReply(m{"listeners": []m{{"proto": "tcp", "localAddr": "::", "localPort": 443}, {"proto": "tcp", "localAddr": "::", "localPort": 22}}})
		}
		return pluginError("unexpected call")
	}, f.hostA.AgentID, f.dbA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	read := func(section string) []HostListRead {
		t.Helper()
		res, err := f.svc.ReadHostLists.Do(ctx, f.callers["operator"], &ReadHostListsRequest{Project: "A", HostIDs: f.hostIDs("A"), Section: section})
		if err != nil {
			t.Fatal(err)
		}
		return res.Hosts
	}

	if h := read("packages"); h[0].Error != "" || h[1].Error != "" {
		t.Fatalf("packages: %+v", h)
	}
	res := f.compare(t, "operator", "packages")
	// The second host has more packages than were read.
	wantStatuses(t, "packages", res, "bash=different", "vim=unknown")
	if h := res.Hosts[1]; h.Source != "apt" || !h.Incomplete || h.Notes[0] != "only 1 of 7000 packages were read" || h.CollectedAtUnix == 0 {
		t.Errorf("host = %+v", h)
	}
	if h := read("services"); h[0].Error != "" || !strings.Contains(h[1].Error, "plugin_not_installed") {
		t.Errorf("services: %+v", h)
	}
	res = f.compare(t, "operator", "services")
	wantStatuses(t, "services", res, "ssh.service=unknown", "x.service=unknown")
	if v := res.Rows[0].Cells[0].Values[0] + "; " + res.Rows[1].Cells[0].Values[0]; v != "active, running; not-found, inactive, dead" {
		t.Errorf("services = %s", v)
	}
	read("listeners")
	wantStatuses(t, "listeners", f.compare(t, "operator", "listeners"), "22/tcp=same", "443/tcp=same")

	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", HostID: f.dbA.ID, Mode: storage.InventoryModeDisabled, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	if h := read("listeners"); h[0].Error != "" || !strings.Contains(h[1].Error, "disabled by policy") {
		t.Errorf("disabled: %+v", h)
	}
	if _, err := f.svc.ReadHostLists.Do(ctx, f.callers["operator"], &ReadHostListsRequest{Project: "A", HostIDs: f.hostIDs("A"), Section: "environment"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("environment: %v", err)
	}
}
