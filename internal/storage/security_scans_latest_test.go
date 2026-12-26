package storage

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// The pre-#430 queries, kept verbatim as the reference the pointer-based
// queries are checked against: same rows, same order, same totals.
const legacyFindingsLatestCond = `f.scan_id = (
		SELECT id FROM host_security_scans s
		 WHERE s.host_id = f.host_id
		 ORDER BY s.started_at_unix DESC
		 LIMIT 1
	)`

const legacyFindingsOrder = ` ORDER BY CASE f.severity
		     WHEN 'critical' THEN 0
		     WHEN 'high'     THEN 1
		     WHEN 'medium'   THEN 2
		     WHEN 'low'      THEN 3
		     WHEN 'info'     THEN 4
		     ELSE 5
		 END,
		 f.scanned_at_unix DESC,
		 f.id ASC
		 LIMIT ? OFFSET ?`

const legacySummariesSQL = `
		SELECT s.host_id, s.id, s.started_at_unix,
		       s.finding_count_critical, s.finding_count_high,
		       s.finding_count_medium, s.finding_count_low, s.finding_count_info
		  FROM host_security_scans s
		 WHERE s.project_id = ?
		   AND s.started_at_unix = (
		       SELECT MAX(started_at_unix) FROM host_security_scans
		        WHERE host_id = s.host_id
		   )`

// legacyListFindings runs the old WHERE / ORDER BY / OFFSET query and
// returns every matching row plus the old COUNT(*) total.
func legacyListFindings(t *testing.T, db *Pool, projectID string, filter ListFindingsFilter) ([]string, int) {
	t.Helper()
	conds := []string{"f.project_id = ?", legacyFindingsLatestCond}
	args := []any{projectID}
	if len(filter.Severity) > 0 {
		conds = append(conds, "f.severity IN ("+placeholders(len(filter.Severity))+")")
		for _, s := range filter.Severity {
			args = append(args, s)
		}
	}
	if len(filter.Category) > 0 {
		conds = append(conds, "f.category IN ("+placeholders(len(filter.Category))+")")
		for _, c := range filter.Category {
			args = append(args, c)
		}
	}
	if filter.HostID != "" {
		conds = append(conds, "f.host_id = ?")
		args = append(args, filter.HostID)
	}
	if q := strings.TrimSpace(filter.Q); q != "" {
		conds = append(conds, "(LOWER(f.title) LIKE ? OR LOWER(f.evidence) LIKE ?)")
		needle := "%" + strings.ToLower(q) + "%"
		args = append(args, needle, needle)
	}
	where := strings.Join(conds, " AND ")
	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM host_security_findings f WHERE `+where, args...).Scan(&total); err != nil {
		t.Fatalf("legacy count: %v", err)
	}
	rows, err := db.Query(`SELECT f.id FROM host_security_findings f WHERE `+where+legacyFindingsOrder,
		append(args, 1_000_000, 0)...)
	if err != nil {
		t.Fatalf("legacy list: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids, total
}

func legacySummaries(t *testing.T, db *Pool, projectID string) map[string]ScanSummary {
	t.Helper()
	rows, err := db.Query(legacySummariesSQL, projectID)
	if err != nil {
		t.Fatalf("legacy summaries: %v", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ScanSummary{}
	for rows.Next() {
		var hostID string
		var s ScanSummary
		if err := rows.Scan(&hostID, &s.ScanID, &s.StartedAtUnix,
			&s.Counts.Critical, &s.Counts.High, &s.Counts.Medium, &s.Counts.Low, &s.Counts.Info); err != nil {
			t.Fatal(err)
		}
		out[hostID] = s
	}
	return out
}

// pagedListFindings walks every keyset page of the new query.
func pagedListFindings(t *testing.T, r *SecurityScansRepo, projectID string, filter ListFindingsFilter) []string {
	t.Helper()
	filter.Limit = 7
	var ids []string
	for page := 0; ; page++ {
		got, next, err := r.ListFindings(context.Background(), AllHosts(), projectID, filter)
		if err != nil {
			t.Fatalf("ListFindings: %v", err)
		}
		for _, f := range got {
			ids = append(ids, f.ID)
		}
		if next == "" {
			return ids
		}
		if page > 10_000 {
			t.Fatal("cursor never ends")
		}
		filter.Cursor = next
	}
}

// securityFixture is the seeded fleet shared by the comparison tests.
type securityFixture struct {
	project, other string
	hosts          []string
}

type scanSaver func(scan *SecurityScan, findings []*SecurityFinding)

// seedSecurityFixture builds two projects, a dozen hosts and up to 35
// scans per host saved in shuffled time order (so the newest scan is
// not always the last saved), with random severities, categories and
// texts. Timestamps are distinct per host, so "latest" is unambiguous.
func seedSecurityFixture(t *testing.T, db *DB, save scanSaver) securityFixture {
	t.Helper()
	ctx := context.Background()
	rng := rand.New(rand.NewSource(430))
	u := &user.User{ID: "u1", Username: "admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(ctx, u); err != nil {
		t.Fatalf("user: %v", err)
	}
	fx := securityFixture{project: "prj-a", other: "prj-b"}
	for _, pid := range []string{fx.project, fx.other} {
		if err := db.Projects().Create(ctx, &Project{ID: pid, Name: pid, Slug: pid, CreatedAt: time.Now().UTC(), CreatedBy: u.ID}); err != nil {
			t.Fatalf("project: %v", err)
		}
	}
	severities := []string{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo, "weird"}
	categories := []string{"ssh", "kernel", "sysctl", "filesystem"}
	titles := []string{"PermitRootLogin yes", "Kernel pointer leak", "World-writable /tmp", "Weak SSH cipher", "ip_forward on"}
	n := 0
	for h := range 14 {
		pid := fx.project
		if h >= 12 {
			pid = fx.other
		}
		// A plain INSERT rather than Hosts().Upsert: the backfill test
		// seeds at schema 42, older than the columns Upsert reads.
		host := struct{ ID string }{ID: fmt.Sprintf("host-%d", h)}
		now := time.Now().UTC()
		if _, err := db.ExecContext(ctx, `INSERT INTO hosts
			(id, project_id, machine_id, fingerprint, fingerprint_fallback, hostname, os, first_seen_at, last_seen_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			host.ID, pid, fmt.Sprintf("m%d", h), fmt.Sprintf("fp%d", h), false, fmt.Sprintf("h%d", h), "linux", now, now); err != nil {
			t.Fatalf("host: %v", err)
		}
		if pid == fx.project {
			fx.hosts = append(fx.hosts, host.ID)
		}
		nScans := rng.Intn(36) // host 0..: some never scanned, some past retention
		for _, k := range rng.Perm(nScans) {
			scan := &SecurityScan{
				ID: fmt.Sprintf("scan-%d-%d", h, k), ProjectID: pid, HostID: host.ID,
				StartedAtUnix: int64(1_000 + 10*k + rng.Intn(5)), ChecksJSON: "[]",
			}
			var findings []*SecurityFinding
			for i := rng.Intn(9); i > 0; i-- {
				n++
				findings = append(findings, &SecurityFinding{
					ID: fmt.Sprintf("f%03d-%05d", rng.Intn(1000), n), FindingID: fmt.Sprintf("fid%d", n),
					CheckID: "c", Category: categories[rng.Intn(len(categories))],
					Severity: severities[rng.Intn(len(severities))], Title: titles[rng.Intn(len(titles))],
					Evidence: fmt.Sprintf("evidence %d", rng.Intn(20)), ReferencesJSON: "[]",
				})
			}
			save(scan, findings)
		}
	}
	return fx
}

func (fx securityFixture) filters() []ListFindingsFilter {
	return []ListFindingsFilter{
		{},
		{Severity: []string{SeverityHigh}},
		{Severity: []string{SeverityCritical, SeverityInfo, "weird"}},
		{Category: []string{"kernel"}},
		{Category: []string{"ssh", "sysctl"}, Severity: []string{SeverityMedium, SeverityLow}},
		{HostID: fx.hosts[1]},
		{HostID: fx.hosts[3], Severity: []string{SeverityHigh, SeverityCritical}},
		{Q: "ROOT"},
		{Q: " evidence 1 "},
		{Q: "tmp", Category: []string{"filesystem"}},
		{Q: "no such text"},
	}
}

type legacySnapshot struct {
	ids       map[int][]string
	totals    map[int]int
	summaries map[string]map[string]ScanSummary
}

func takeLegacySnapshot(t *testing.T, db *Pool, fx securityFixture) legacySnapshot {
	t.Helper()
	snap := legacySnapshot{ids: map[int][]string{}, totals: map[int]int{}, summaries: map[string]map[string]ScanSummary{}}
	for i, f := range fx.filters() {
		snap.ids[i], snap.totals[i] = legacyListFindings(t, db, fx.project, f)
	}
	for _, pid := range []string{fx.project, fx.other} {
		snap.summaries[pid] = legacySummaries(t, db, pid)
	}
	return snap
}

func assertMatchesLegacy(t *testing.T, db *DB, fx securityFixture, snap legacySnapshot) {
	t.Helper()
	repo := db.SecurityScans()
	nonEmpty := 0
	for i, f := range fx.filters() {
		got := pagedListFindings(t, repo, fx.project, f)
		if !reflect.DeepEqual(got, snap.ids[i]) {
			t.Fatalf("filter %+v: rows differ\n got  %v\n want %v", f, got, snap.ids[i])
		}
		n, capped, err := repo.CountFindings(context.Background(), AllHosts(), fx.project, f)
		if err != nil || capped || n != snap.totals[i] {
			t.Fatalf("filter %+v: count = %d capped=%v err=%v; want %d", f, n, capped, err, snap.totals[i])
		}
		if len(got) > 0 {
			nonEmpty++
		}
	}
	if nonEmpty < 8 {
		t.Fatalf("fixture too sparse: only %d filters matched rows", nonEmpty)
	}
	for pid, want := range snap.summaries {
		got, err := repo.LatestSummariesForProject(context.Background(), pid)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) || len(want) == 0 {
			t.Fatalf("project %s summaries differ\n got  %v\n want %v", pid, got, want)
		}
	}
}

// Rows written through Save (with retention pruning) come back from the
// pointer-based queries exactly as the old per-row-subquery queries
// return them on the same data.
func TestSecurityLatest_SaveMatchesLegacyQueries(t *testing.T) {
	db := openTestDB(t, ":memory:")
	fx := seedSecurityFixture(t, db, func(scan *SecurityScan, findings []*SecurityFinding) {
		if err := db.SecurityScans().Save(context.Background(), scan, findings); err != nil {
			t.Fatalf("Save: %v", err)
		}
	})
	assertMatchesLegacy(t, db, fx, takeLegacySnapshot(t, db.Pool, fx))
}

// Rows written under the pre-#430 schema get their pointer and
// severity_rank from migration 43, and the new queries then return what
// the old ones returned before the migration.
func TestSecurityLatest_MigrationBackfillMatchesLegacyQueries(t *testing.T) {
	raw, err := sql.Open("sqlite", buildDSN(t.TempDir()+"/backfill.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	migrateTo(t, raw, 42)
	db := &DB{Pool: newPool(raw, raw, nil)}
	fx := seedSecurityFixture(t, db, func(scan *SecurityScan, findings []*SecurityFinding) {
		insertScanPre430(t, db.Pool, scan, findings)
	})
	snap := takeLegacySnapshot(t, db.Pool, fx)

	if err := runMigrations(raw, sqliteDialect{}); err != nil {
		t.Fatalf("runMigrations: %v", err)
	}
	assertMatchesLegacy(t, db, fx, snap)
}

// insertScanPre430 writes a scan the way Save did before migration 43
// (no severity_rank, no pointer; retention is not needed here).
func insertScanPre430(t *testing.T, db *Pool, scan *SecurityScan, findings []*SecurityFinding) {
	t.Helper()
	c := countSeverities(findings)
	if _, err := db.Exec(`INSERT INTO host_security_scans (id, project_id, host_id, started_at_unix, elapsed_ms,
		finding_count_critical, finding_count_high, finding_count_medium, finding_count_low, finding_count_info)
		VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?, ?)`,
		scan.ID, scan.ProjectID, scan.HostID, scan.StartedAtUnix, c.Critical, c.High, c.Medium, c.Low, c.Info); err != nil {
		t.Fatalf("seed scan: %v", err)
	}
	for _, f := range findings {
		if _, err := db.Exec(`INSERT INTO host_security_findings (id, scan_id, host_id, project_id, finding_id,
			check_id, category, severity, title, description, evidence, remediation, scanned_at_unix)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, '', ?)`,
			f.ID, scan.ID, scan.HostID, scan.ProjectID, f.FindingID, f.CheckID, f.Category, f.Severity,
			f.Title, f.Evidence, scan.StartedAtUnix); err != nil {
			t.Fatalf("seed finding: %v", err)
		}
	}
}

func explainPlan(t *testing.T, db *Pool, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	return strings.Join(plan, "; ")
}

// assertPlan fails unless every wanted index appears in the plan and
// nothing scans a whole table or runs a per-row subquery.
func assertPlan(t *testing.T, name, plan string, indexes ...string) {
	t.Helper()
	t.Logf("%s: %s", name, plan)
	for _, idx := range indexes {
		if !strings.Contains(plan, idx) {
			t.Errorf("%s: plan = %s; want index %s", name, plan, idx)
		}
	}
	for _, bad := range []string{"CORRELATED", "SCAN f", "SCAN l", "SCAN s", "SCAN host_security"} {
		if strings.Contains(plan, bad) {
			t.Errorf("%s: plan = %s; must not contain %q", name, plan, bad)
		}
	}
}

func TestSecurityLatest_QueryPlansUseIndexes(t *testing.T) {
	skipOnPostgres(t, "EXPLAIN QUERY PLAN is SQLite's")
	db := openTestDB(t, ":memory:")
	// ANALYZE-free plans: what a fresh install gets.
	cursor := encodeFindingCursor(&SecurityFinding{ID: "x", Severity: SeverityHigh, ScannedAtUnix: 5})
	for name, filter := range map[string]ListFindingsFilter{
		"all":      {},
		"filtered": {Severity: []string{SeverityHigh}, Category: []string{"ssh"}, Q: "root"},
		"cursor":   {Cursor: cursor},
	} {
		q, args, err := listFindingsQuery(AllHosts(), "p", filter)
		if err != nil {
			t.Fatal(err)
		}
		assertPlan(t, "list/"+name, explainPlan(t, db.Pool, q, args...),
			"idx_security_latest_project", "idx_security_findings_scan_rank")
	}
	q, args, _ := listFindingsQuery(AllHosts(), "p", ListFindingsFilter{HostID: "h"})
	assertPlan(t, "list/host", explainPlan(t, db.Pool, q, args...),
		"sqlite_autoindex_host_security_latest_scans_1", "idx_security_findings_scan_rank")

	where, wargs := findingsWhere(AllHosts(), "p", ListFindingsFilter{})
	wargs = append(slices.Repeat(wargs, currentFindingsArgs), 10001)
	assertPlan(t, "count", explainPlan(t, db.Pool,
		countFindingsQuery(where), wargs...),
		"idx_security_latest_project", "idx_security_findings_scan_rank")
	assertPlan(t, "summaries", explainPlan(t, db.Pool, latestSummariesSQL+`l.project_id = ?`, "p"),
		"idx_security_latest_project", "sqlite_autoindex_host_security_scans_1")
}

// The pointer follows the newest scan by started_at, not the last one
// saved, survives retention, and goes away with the host.
func TestSecurityLatest_PointerMaintainedBySave(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	fx := seedSecurityFixture(t, db, func(*SecurityScan, []*SecurityFinding) {})
	host := fx.hosts[0]
	pointer := func() string {
		var id string
		if err := db.QueryRow(`SELECT scan_id FROM host_security_latest_scans WHERE host_id = ?`, host).Scan(&id); err != nil {
			return "none"
		}
		return id
	}
	save := func(id string, at int64) {
		if err := db.SecurityScans().Save(ctx, &SecurityScan{ID: id, ProjectID: fx.project, HostID: host, StartedAtUnix: at}, nil); err != nil {
			t.Fatal(err)
		}
	}
	save("new", 200)
	save("old", 100) // arrives late, but is older
	if got := pointer(); got != "new" {
		t.Fatalf("pointer = %s; want new", got)
	}
	for i := range SCAN_KEEP_PER_HOST + 2 {
		save(fmt.Sprintf("r%d", i), int64(300+i))
	}
	if got := pointer(); got != fmt.Sprintf("r%d", SCAN_KEEP_PER_HOST+1) {
		t.Fatalf("pointer after retention = %s", got)
	}
	save("tie", int64(300+SCAN_KEEP_PER_HOST+1)) // same second: last saved wins
	if got := pointer(); got != "tie" {
		t.Fatalf("pointer on tie = %s; want tie", got)
	}
	if latest, _, err := db.SecurityScans().LatestForHost(ctx, host); err != nil || latest.ID != "tie" {
		t.Fatalf("LatestForHost = %v, %v; want tie (same tie-break as the pointer)", latest, err)
	}
	if _, err := db.Exec(`DELETE FROM hosts WHERE id = ?`, host); err != nil {
		t.Fatal(err)
	}
	if got := pointer(); got != "none" {
		t.Fatalf("pointer survived host delete: %s", got)
	}
}
