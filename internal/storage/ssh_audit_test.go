package storage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func sshKey(kind, user, fp string, line int64) *storage.SSHKey {
	return &storage.SSHKey{Kind: kind, User: user, Path: "/k", Line: line, KeyType: "ssh-ed25519", Bits: 256, Fingerprint: fp, Comment: "me_" + user}
}

func saveSSHAudit(
	t *testing.T, db *storage.DB, h *storage.Host, hash string, keys []*storage.SSHKey, findings ...*storage.AuditFinding,
) storage.SharedKeys {
	t.Helper()
	return saveSSHAuditAt(t, db, h, 100, hash, keys, findings...)
}

func saveSSHAuditAt(
	t *testing.T, db *storage.DB, h *storage.Host, at int64, hash string, keys []*storage.SSHKey, findings ...*storage.AuditFinding,
) storage.SharedKeys {
	t.Helper()
	var shared storage.SharedKeys
	err := db.SSHAudits().Save(context.Background(), &storage.HostSnapshot{
		HostID: h.ID, ProjectID: h.ProjectID, CollectedAtUnix: at, UpdatedAtUnix: at, Payload: []byte(`{"v":"` + hash + `"}`), ContentHash: hash,
	}, keys, func(s storage.SharedKeys) []*storage.AuditFinding {
		shared = s
		return findings
	})
	if err != nil {
		t.Fatal(err)
	}
	return shared
}

func sshFinding(rule, severity string) *storage.AuditFinding {
	return &storage.AuditFinding{Confidence: "high",
		CheckID: "ssh_audit." + rule, Category: "ssh", Severity: severity, Title: rule, Evidence: "/etc/ssh/sshd_config:1"}
}

func TestSSHAudits_SaveReplacesAndShares(t *testing.T) {
	ctx := context.Background()
	db := storagetest.OpenDB(t)
	fl := storagetest.SeedFleet(t, db, 2, 3)
	a, b, archived, other := fl.Hosts[0][0], fl.Hosts[0][1], fl.Hosts[0][2], fl.Hosts[1][0]
	repo := db.SSHAudits()

	if _, err := repo.Get(ctx, a.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Get before Save = %v", err)
	}
	if _, audited, err := repo.Findings(ctx, storage.AllHosts(), a.ID); err != nil || audited {
		t.Fatalf("audited = %v, %v", audited, err)
	}
	k := []*storage.SSHKey{sshKey(storage.SSHKeyHost, "", "SHA256:host", 0), sshKey(storage.SSHKeyAuthorized, "root", "SHA256:one", 1)}
	for _, h := range []*storage.Host{b, archived, other} {
		saveSSHAudit(t, db, h, "x", k)
	}
	if err := db.Hosts().Archive(ctx, archived.ID, fl.Admin.ID, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	many := slices.Clone(k)
	cmd := "secret"
	for i := range 250 {
		many = append(many, sshKey(storage.SSHKeyAuthorized, "u", fmt.Sprintf("SHA256:m%03d", i), int64(i)))
	}
	many[1].Options = []storage.SSHKeyOption{{Name: "command", Value: &cmd, Known: true}, {Name: "restrict", Known: true}}
	many[1].Truncated = true
	rev, _, _ := db.Hosts().HostListRevision(ctx, storage.AllHosts(), a.ProjectID)
	// Only b counts: not itself, an archived host or another project.
	shared := saveSSHAudit(t, db, a, "1", many, sshFinding("a", "high"), sshFinding("b", "critical"))
	for _, s := range []storage.SharedKey{shared[storage.SSHKeyHost]["SHA256:host"], shared[storage.SSHKeyAuthorized]["SHA256:one"]} {
		if s.Hosts != 1 || s.Example != b.Hostname {
			t.Errorf("shared = %+v", s)
		}
	}
	if len(shared[storage.SSHKeyAuthorized]) != 1 {
		t.Errorf("shared = %v", shared)
	}
	if now, _, _ := db.Hosts().HostListRevision(ctx, storage.AllHosts(), a.ProjectID); now == rev {
		t.Error("the host list revision did not move")
	}
	got, _, err := repo.Findings(ctx, storage.AllHosts(), a.ID)
	if err != nil || len(got) != 2 || got[0].CheckID != "ssh_audit.b" || got[0].Confidence != "high" || got[0].ScannedAtUnix != 100 {
		t.Fatalf("findings = %+v, %v", got, err)
	}

	page, next, err := repo.Keys(ctx, storage.AllHosts(), storage.SSHKeyFilter{ProjectID: a.ProjectID, HostID: a.ID}, storage.PageOpts{})
	if err != nil || len(page) != 50 || next == "" || page[0].Kind != storage.SSHKeyHost || !page[1].Truncated ||
		len(page[1].Options) != 2 || *page[1].Options[0].Value != "secret" || page[1].Options[1].Value != nil || page[1].Hostname != a.Hostname {
		t.Fatalf("page = %d keys, %+v, %v", len(page), page[1], err)
	}

	// Unchanged content keeps the keys; the findings follow the rules.
	saveSSHAudit(t, db, a, "1", nil)
	if page, _, _ = repo.Keys(ctx, storage.AllHosts(), storage.SSHKeyFilter{ProjectID: a.ProjectID, HostID: a.ID}, storage.PageOpts{}); len(page) != 50 {
		t.Errorf("keys after an unchanged save: %d", len(page))
	}
	if got, audited, _ := repo.Findings(ctx, storage.AllHosts(), a.ID); len(got) != 0 || !audited {
		t.Errorf("findings = %v, audited %v", got, audited)
	}
	saveSSHAudit(t, db, a, "2", k[:1])
	if page, _, _ = repo.Keys(ctx, storage.AllHosts(), storage.SSHKeyFilter{ProjectID: a.ProjectID, HostID: a.ID}, storage.PageOpts{}); len(page) != 1 {
		t.Errorf("keys after a changed save: %d", len(page))
	}

	if u, err := db.InventoryUsage(ctx); err != nil || u.SSHAudits != 4 || u.SSHKeys != 7 {
		t.Errorf("usage = %+v, %v", u, err)
	}
	if _, err := db.Exec(`DELETE FROM hosts WHERE id = ?`, b.ID); err != nil {
		t.Fatal(err)
	}
	if u, _ := db.InventoryUsage(ctx); u.SSHAudits != 3 || u.SSHKeys != 5 {
		t.Errorf("usage after a host is deleted = %+v", u)
	}
}

// A key on many hosts is not counted again for each of them, and none is
// told that it shares a key with itself.
func TestSSHAudits_CommonKeys(t *testing.T) {
	db := storagetest.OpenDB(t)
	fl := storagetest.SeedFleet(t, db, 2, 104)
	hosts := fl.Hosts[0]
	common := []*storage.SSHKey{sshKey(storage.SSHKeyAuthorized, "root", "common", 1)}
	count := func(h *storage.Host) storage.SharedKey {
		t.Helper()
		return saveSSHAudit(t, db, h, "c", common)[storage.SSHKeyAuthorized]["common"]
	}
	// Below 100 every count is exact.
	for i, h := range hosts[:101] {
		if got := count(h).Hosts; got != i {
			t.Fatalf("host %d shares the key with %d others, want %d", i, got, i)
		}
	}
	// From then on one count serves for a while.
	if got := count(hosts[101]).Hosts; got != 100 {
		t.Fatalf("a common key is on %d other hosts, want the 100 counted before", got)
	}
	if got := count(hosts[0]); got.Example == hosts[0].Hostname || got.Hosts != 101 {
		t.Fatalf("the example's own audit says %+v, want another example of 101", got)
	}
	// Only in this project and for this kind.
	if got := count(fl.Hosts[1][0]); got.Hosts != 0 {
		t.Fatalf("another project shares it with %d hosts", got.Hosts)
	}
	host := []*storage.SSHKey{sshKey(storage.SSHKeyHost, "", "common", 1)}
	if got := saveSSHAudit(t, db, hosts[102], "h", host)[storage.SSHKeyHost]["common"]; got.Hosts != 0 {
		t.Fatalf("as a host key it is shared with %d hosts", got.Hosts)
	}
}

func TestSSHAudits_KeySearch(t *testing.T) {
	ctx := context.Background()
	db := storagetest.OpenDB(t)
	fl := storagetest.SeedFleet(t, db, 2, 6)
	total := 0
	for i, h := range slices.Concat(fl.Hosts...) {
		var keys []*storage.SSHKey
		for j := range 50 {
			keys = append(keys, sshKey(storage.SSHKeyAuthorized, fmt.Sprintf("u%d", j%2), fmt.Sprintf("SHA256:%02d", j), int64(j)))
		}
		saveSSHAudit(t, db, h, fmt.Sprint(i), append(keys, sshKey(storage.SSHKeyHost, "", "SHA256:00", 0)))
		if i < 6 {
			total += 51
		}
	}
	project := fl.Projects[0].ID
	checkPaging(t, pagingCase{
		list: func(page storage.PageOpts) ([]string, string, error) {
			keys, next, err := db.SSHAudits().Keys(ctx, storage.AllHosts(), storage.SSHKeyFilter{ProjectID: project}, page)
			ids := make([]string, len(keys))
			for i, k := range keys {
				ids[i] = fmt.Sprintf("%s %s %03d", k.Fingerprint, k.HostID, k.Seq)
			}
			return ids, next, err
		},
		want: func() []string {
			var want []string
			for _, h := range fl.Hosts[0] {
				for j := range 50 {
					want = append(want, fmt.Sprintf("SHA256:%02d %s %03d", j, h.ID, j))
				}
				want = append(want, fmt.Sprintf("SHA256:00 %s 050", h.ID))
			}
			slices.Sort(want)
			return want
		}(),
	})
	for name, c := range map[string]struct {
		f    storage.SSHKeyFilter
		want int
	}{
		"fingerprint":      {storage.SSHKeyFilter{Fingerprint: "SHA256:00"}, 12},
		"kind":             {storage.SSHKeyFilter{Fingerprint: "SHA256:00", Kind: storage.SSHKeyHost}, 6},
		"comment":          {storage.SSHKeyFilter{Comment: "ME_U1", Fingerprint: "SHA256:01"}, 6},
		"wildcard is text": {storage.SSHKeyFilter{Comment: "me%"}, 0},
		"user of a host":   {storage.SSHKeyFilter{HostID: fl.Hosts[0][0].ID, User: "u1"}, 25},
		"other project":    {storage.SSHKeyFilter{HostID: fl.Hosts[1][0].ID}, 0},
	} {
		c.f.ProjectID = project
		if got, _, err := db.SSHAudits().Keys(ctx, storage.AllHosts(), c.f, storage.PageOpts{Limit: 200}); err != nil || len(got) != c.want {
			t.Errorf("%s: %d keys, %v; want %d", name, len(got), err, c.want)
		}
	}
}

// TestSSHAudits_KeyPagesNeedNoSort: a page of all of a project's keys is
// read straight from an index, however many there are.
func TestSSHAudits_KeyPagesNeedNoSort(t *testing.T) {
	storage.SkipOnPostgres(t, "EXPLAIN QUERY PLAN is SQLite's")
	db := storage.OpenTestDB(t, ":memory:")
	for _, after := range []string{"", " AND (k.fingerprint, k.host_id, k.seq) > ('f', 'h', 1)"} {
		plan := queryPlan(t, db, `EXPLAIN QUERY PLAN SELECT k.comment FROM host_ssh_keys k JOIN hosts h ON h.id = k.host_id
			WHERE k.project_id = 'p' AND h.archived_at IS NULL`+after+` ORDER BY k.fingerprint, k.host_id, k.seq LIMIT 51`)
		if !strings.Contains(plan, "idx_host_ssh_keys_fingerprint") || strings.Contains(plan, "TEMP B-TREE") {
			t.Errorf("plan = %q; want a search of idx_host_ssh_keys_fingerprint without a sort", plan)
		}
	}
}

// The SSH audit's findings replace sys-security's ssh.config on hosts
// that have one, in the list, its count and the host summaries, and
// nothing else changes.
func TestSecurityFindings_SSHAuditReplacesSSHConfig(t *testing.T) {
	ctx := context.Background()
	db := storagetest.OpenDB(t)
	fl := storagetest.SeedFleet(t, db, 1, 3)
	audited, plain, unscanned := fl.Hosts[0][0], fl.Hosts[0][1], fl.Hosts[0][2]
	project := audited.ProjectID
	for _, h := range []*storage.Host{audited, plain} {
		mk := func(id, check, sev string) *storage.SecurityFinding {
			return &storage.SecurityFinding{ID: h.ID + id, FindingID: id, CheckID: check, Category: "c", Severity: sev, Title: id}
		}
		if err := db.SecurityScans().Save(ctx, &storage.SecurityScan{
			ID: "s-" + h.ID, ProjectID: project, HostID: h.ID, StartedAtUnix: time.Now().Unix(),
		}, []*storage.SecurityFinding{mk("root", "ssh.config", "high"), mk("kernel", "kernel.eol", "high")}); err != nil {
			t.Fatal(err)
		}
	}
	saveSSHAuditAt(t, db, audited, time.Now().Unix(), "1", nil, sshFinding("weak", "medium"), sshFinding("root_login", "low"))
	saveSSHAudit(t, db, unscanned, "1", nil, sshFinding("weak", "medium"))

	got := map[string][]string{}
	cursor, pages := "", 0
	for {
		page, next, err := db.SecurityScans().ListFindings(ctx, storage.AllHosts(), project, storage.ListFindingsFilter{Limit: 2, Cursor: cursor})
		if err != nil || pages > 5 {
			t.Fatal(pages, err)
		}
		pages++
		for _, f := range page {
			got[f.HostID] = append(got[f.HostID], f.CheckID)
		}
		if cursor = next; cursor == "" {
			break
		}
	}
	for id, want := range map[string][]string{
		audited.ID:   {"kernel.eol", "ssh_audit.weak", "ssh_audit.root_login"},
		plain.ID:     {"kernel.eol", "ssh.config"},
		unscanned.ID: {"ssh_audit.weak"},
	} {
		slices.Sort(got[id])
		slices.Sort(want)
		if !slices.Equal(got[id], want) {
			t.Errorf("findings of %s = %v; want %v", id, got[id], want)
		}
	}
	for want, f := range map[int]storage.ListFindingsFilter{
		6: {}, 3: {Severity: []string{"high"}}, 2: {Q: "WEAK"},
	} {
		if n, _, err := db.SecurityScans().CountFindings(ctx, storage.AllHosts(), project, f); err != nil || n != want {
			t.Errorf("count %+v = %d, %v; want %d", f, n, err, want)
		}
	}
	// Ids match as well as the text, in every kind of result.
	both := storage.ListFindingsFilter{Q: "root", OrFindingIDs: []string{"ssh_audit.weak", "ker*"}, Limit: 2}
	n, _, err := db.SecurityScans().CountFindings(ctx, storage.AllHosts(), project, both)
	if err != nil || n != 6 {
		t.Errorf("text or id: count = %d, %v; want 6", n, err)
	}
	var found []string
	for more := true; more; more = both.Cursor != "" {
		page, next, err := db.SecurityScans().ListFindings(ctx, storage.AllHosts(), project, both)
		if err != nil || len(found) > n {
			t.Fatal(found, err)
		}
		for _, f := range page {
			found = append(found, f.FindingID)
		}
		both.Cursor = next
	}
	slices.Sort(found)
	if want := []string{"kernel", "kernel", "root", "ssh_audit.root_login", "ssh_audit.weak", "ssh_audit.weak"}; !slices.Equal(found, want) {
		t.Errorf("text or id = %v; want %v", found, want)
	}
	// "_" is no pattern.
	if n, _, err := db.SecurityScans().CountFindings(ctx, storage.AllHosts(), project, storage.ListFindingsFilter{Q: "-", OrFindingIDs: []string{"r__t"}}); err != nil || n != 0 {
		t.Errorf("id with _ = %d, %v; want 0", n, err)
	}
	sums, err := db.SecurityScans().LatestSummariesForProject(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	if c := sums[audited.ID].Counts; c != (storage.SeverityCounts{High: 1, Medium: 1, Low: 1}) {
		t.Errorf("audited counts = %+v", c)
	}
	if c := sums[plain.ID].Counts; c != (storage.SeverityCounts{High: 2}) {
		t.Errorf("plain counts = %+v", c)
	}
	if s := sums[unscanned.ID]; s != (storage.ScanSummary{Counts: storage.SeverityCounts{Medium: 1}}) {
		t.Errorf("never scanned, with an audit = %+v", s)
	}
	saveSSHAudit(t, db, unscanned, "2", nil)
	if sums, err = db.SecurityScans().LatestSummariesForHosts(ctx, []string{unscanned.ID}); err != nil || len(sums) != 0 {
		t.Errorf("never scanned, clean audit = %+v, %v; want no summary", sums, err)
	}
}

// The policy decides whether an audit counts in the badges, so every
// change of it moves the project's host-list revision.
func TestInventoryPolicyMovesHostListRevision(t *testing.T) {
	ctx := context.Background()
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 2, 1).Hosts[0][0]
	policy := &storage.InventoryPolicy{ProjectID: h.ProjectID, Mode: storage.InventoryModeFull, UpdatedAtUnix: 1}
	rev := func() int64 {
		t.Helper()
		r, _, err := db.Hosts().HostListRevision(ctx, storage.AllHosts(), h.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	last := rev()
	for _, step := range []struct {
		name string
		do   func() error
	}{
		{"insert", func() error { return db.InventoryPolicies().Put(ctx, policy) }},
		{"update", func() error {
			policy.Skip = map[string]bool{storage.InventoryKindSSHAudit: true}
			return db.InventoryPolicies().Put(ctx, policy)
		}},
		{"delete", func() error { return db.InventoryPolicies().Delete(ctx, h.ProjectID, "") }},
	} {
		if err := step.do(); err != nil {
			t.Fatal(err)
		}
		if now := rev(); now <= last {
			t.Errorf("%s: revision %d after %d", step.name, now, last)
		} else {
			last = now
		}
	}
}
