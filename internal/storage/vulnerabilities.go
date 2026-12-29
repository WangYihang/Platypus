package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// VulnerabilitySource is the file with the known vulnerabilities of a
// distribution, as it was last read (#603).
type VulnerabilitySource struct {
	ID string
	// ETag is of the download, File tells the file that was read from another.
	ETag, File string
	Releases   []string
	CheckedAt  int64
	ImportedAt int64
	Error      string
}

// VulnerabilitiesRepo stores what is known of the distributions, and which of it
// the hosts have.
type VulnerabilitiesRepo struct{ db *Pool }

func (db *DB) Vulnerabilities() *VulnerabilitiesRepo { return &VulnerabilitiesRepo{db: db.Pool} }

// Sources returns the sources by id.
func (r *VulnerabilitiesRepo) Sources(ctx context.Context) (map[string]*VulnerabilitySource, error) {
	out := map[string]*VulnerabilitySource{}
	_, err := queryRows(ctx, r.db, `SELECT id, etag, file, releases, checked_at_unix, imported_at_unix, error FROM vulnerability_sources`, nil, 0,
		func(row rowScanner) (s *VulnerabilitySource, err error) {
			s = &VulnerabilitySource{}
			var releases string
			err = row.Scan(&s.ID, &s.ETag, &s.File, &releases, &s.CheckedAt, &s.ImportedAt, &s.Error)
			s.Releases = strings.Fields(releases)
			out[s.ID] = s
			return s, err
		})
	if err != nil {
		return nil, fmt.Errorf("vulnerability_sources: %w", err)
	}
	return out, nil
}

// SaveSource stores s.
func (r *VulnerabilitiesRepo) SaveSource(ctx context.Context, s *VulnerabilitySource) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO vulnerability_sources (id, etag, file, releases, checked_at_unix, imported_at_unix, error)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET etag = excluded.etag, file = excluded.file, releases = excluded.releases,
			checked_at_unix = excluded.checked_at_unix, imported_at_unix = excluded.imported_at_unix, error = excluded.error`,
		s.ID, s.ETag, s.File, strings.Join(s.Releases, " "), s.CheckedAt, s.ImportedAt, truncateUTF8(s.Error, inventoryErrorMax))
	if err != nil {
		return fmt.Errorf("vulnerability_sources: %w", err)
	}
	return nil
}

// HasData says whether something is known of a release.
func (r *VulnerabilitiesRepo) HasData(ctx context.Context, source, release string) (there bool, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM vulnerability_data WHERE source = ? AND release = ?)`, source, release).Scan(&there)
	return there, err
}

// Data returns what is known of the packages in a release, as ReplaceData had
// it; without names of all.
func (r *VulnerabilitiesRepo) Data(ctx context.Context, source, release string, names []string) (map[string][]byte, error) {
	out := map[string][]byte{}
	read := func(where string, args []any) error {
		_, err := queryRows(ctx, r.db, `SELECT package, payload, encoding FROM vulnerability_data WHERE source = ? AND release = ?`+where,
			append([]any{source, release}, args...), 0, func(row rowScanner) (n int, err error) {
				var name, payload, encoding string
				if err := row.Scan(&name, &payload, &encoding); err != nil {
					return 0, err
				}
				out[name] = decodeSnapshotPayload(payload, encoding)
				return 0, nil
			})
		if err != nil {
			return fmt.Errorf("vulnerability_data: %w", err)
		}
		return nil
	}
	if names == nil {
		return out, read("", nil)
	}
	for len(names) > 0 {
		n := min(len(names), 500)
		list, args := inList(names[:n])
		if err := read(` AND package IN (`+list+`)`, args); err != nil {
			return nil, err
		}
		names = names[n:]
	}
	return out, nil
}

// ReplaceData makes packages all that is known of a release. data returns what
// to store of one, given what was stored. Only a few are in memory at a time.
func (r *VulnerabilitiesRepo) ReplaceData(ctx context.Context, source, release string, packages []string, data func(name string, old []byte) ([]byte, error)) error {
	rows := make([][]any, 0, len(packages))
	for names := range slices.Chunk(packages, 20) {
		old, err := r.Data(ctx, source, release, names)
		if err != nil {
			return err
		}
		for _, name := range names {
			raw, err := data(name, old[name])
			if err != nil {
				return err
			}
			payload, encoding, err := encodeSnapshotPayload(raw, true)
			if err != nil {
				return err
			}
			rows = append(rows, []any{source, release, name, payload, encoding})
		}
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM vulnerability_data WHERE source = ? AND release = ?`, source, release); err != nil {
			return fmt.Errorf("vulnerability_data: %w", err)
		}
		_, err := insertRows(ctx, tx, "vulnerability_data", "source, release, package, payload, encoding", "", rows)
		return err
	})
}

// ComparedHost is what a host is compared by, and Basis what it was last.
type ComparedHost struct {
	HostID, ProjectID, Platform, Version string
	// List is the content hash of its packages, empty while they are not known.
	List, Basis string
	// Off: the policy in effect leaves the host out.
	Off bool
}

// ComparedHosts returns the hosts that are in use.
func (r *VulnerabilitiesRepo) ComparedHosts(ctx context.Context) ([]ComparedHost, error) {
	return r.comparedHosts(ctx, "", nil)
}

// ComparedHost returns one of them, or ErrNotFound.
func (r *VulnerabilitiesRepo) ComparedHost(ctx context.Context, hostID string) (*ComparedHost, error) {
	out, err := r.comparedHosts(ctx, ` WHERE l.host_id = ?`, []any{hostID})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

func (r *VulnerabilitiesRepo) comparedHosts(ctx context.Context, where string, args []any) ([]ComparedHost, error) {
	out, err := queryRows(ctx, r.db, `SELECT l.host_id, l.project_id, COALESCE(l.platform, ''), COALESCE(l.platform_version, ''),
			COALESCE(p.content_hash, ''), COALESCE(c.basis, ''), CASE WHEN `+vulnerabilitiesOn+` THEN 0 ELSE 1 END
		  FROM (SELECT hosts.*, hosts.id AS host_id FROM hosts WHERE archived_at IS NULL AND approval_status = 'approved') l`+policyJoin+`
		  LEFT JOIN host_package_lists p ON p.host_id = l.host_id LEFT JOIN host_vulnerability_checks c ON c.host_id = l.host_id`+where+`
		 ORDER BY l.host_id`, args, 0,
		func(row rowScanner) (h ComparedHost, err error) {
			var off int
			err = row.Scan(&h.HostID, &h.ProjectID, &h.Platform, &h.Version, &h.List, &h.Basis, &off)
			h.Off = off == 1
			return h, err
		})
	if err != nil {
		return nil, fmt.Errorf("hosts: compared: %w", err)
	}
	return out, nil
}

// States of a VulnerabilityCheck.
const (
	// VulnerabilitiesCompared: the packages of the host were compared.
	VulnerabilitiesCompared = "compared"
	// VulnerabilitiesOldPlugin: the host does not say what its packages were built
	// from, so nothing or not all could be compared.
	VulnerabilitiesOldPlugin = "old_plugin"
	// VulnerabilitiesNoData: there is no data for the system of the host.
	VulnerabilitiesNoData = "no_data"
	// VulnerabilitiesNotLoaded: there would be, but the server does not have it.
	VulnerabilitiesNotLoaded = "not_loaded"
	// VulnerabilitiesOff: the comparison was turned off, for all or by the policy.
	VulnerabilitiesOff = "off"
	// VulnerabilitiesNever: the packages of the host are not known. Such a host
	// has no check.
	VulnerabilitiesNever = "never"
)

// VulnerabilityCheck says how the comparison of a host went.
type VulnerabilityCheck struct {
	HostID, ProjectID string
	State             string
	// Packages are installed, of which Unknown could not be compared.
	Packages, Unknown int
	// Basis tells what was compared with what: the same gives the same.
	Basis    string
	JudgedAt int64
}

// Check returns that of a host, or ErrNotFound.
func (r *VulnerabilitiesRepo) Check(ctx context.Context, hostID string) (*VulnerabilityCheck, error) {
	c := &VulnerabilityCheck{HostID: hostID}
	err := r.db.QueryRowContext(ctx, `SELECT project_id, state, packages, unknown, basis, judged_at_unix FROM host_vulnerability_checks WHERE host_id = ?`, hostID).
		Scan(&c.ProjectID, &c.State, &c.Packages, &c.Unknown, &c.Basis, &c.JudgedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("host_vulnerability_checks: %w", err)
	}
	return c, nil
}

// VulnerablePackage is a package in one version with all its vulnerabilities.
type VulnerablePackage struct {
	// ID follows from everything else, so it never changes.
	ID                 string
	Package, Installed string
	Found              []PackageVulnerability
}

// PackageVulnerability is one that a VulnerablePackage has.
type PackageVulnerability struct {
	ID, Severity, Fixed, Pro string
	Since                    int64
}

// SaveHost makes packages those that are installed on the host. What waits for a
// restart stays, unless the host has it again.
func (r *VulnerabilitiesRepo) SaveHost(ctx context.Context, c *VulnerabilityCheck, packages []*VulnerablePackage) error {
	ids := make([]string, len(packages))
	links := make([][]any, len(packages))
	for i, p := range packages {
		ids[i], links[i] = p.ID, []any{c.HostID, p.ID, c.ProjectID}
	}
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := saveVulnerablePackages(ctx, tx, packages, ids); err != nil {
			return err
		}
		old := `DELETE FROM host_vulnerable_packages WHERE host_id = ?`
		if c.State == VulnerabilitiesCompared {
			old += ` AND waits = ''`
		}
		if _, err := tx.ExecContext(ctx, old, c.HostID); err != nil {
			return fmt.Errorf("host_vulnerable_packages: %w", err)
		}
		if _, err := insertRows(ctx, tx, "host_vulnerable_packages", "host_id, package_id, project_id", "ON CONFLICT DO NOTHING", links); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM host_vulnerable_packages WHERE host_id = ? AND waits <> '' AND EXISTS (
			SELECT 1 FROM package_vulnerabilities was JOIN package_vulnerabilities v ON v.package = was.package AND v.vulnerability = was.vulnerability
			  JOIN host_vulnerable_packages h ON h.package_id = v.package_id
			 WHERE was.package_id = host_vulnerable_packages.package_id AND h.host_id = ? AND h.waits = '')`, c.HostID, c.HostID); err != nil {
			return fmt.Errorf("host_vulnerable_packages: waiting: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO host_vulnerability_checks (host_id, project_id, state, packages, unknown, basis, judged_at_unix)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(host_id) DO UPDATE SET project_id = excluded.project_id, state = excluded.state, packages = excluded.packages,
				unknown = excluded.unknown, basis = excluded.basis, judged_at_unix = excluded.judged_at_unix`,
			c.HostID, c.ProjectID, c.State, c.Packages, c.Unknown, c.Basis, c.JudgedAt); err != nil {
			return fmt.Errorf("host_vulnerability_checks: %w", err)
		}
		return nil
	})
}

// saveVulnerablePackages adds those that are new.
func saveVulnerablePackages(ctx context.Context, tx *sql.Tx, packages []*VulnerablePackage, ids []string) error {
	known := map[string]bool{}
	for rest := ids; len(rest) > 0; rest = rest[min(len(rest), 500):] {
		list, args := inList(rest[:min(len(rest), 500)])
		if _, err := queryRows(ctx, tx, `SELECT id FROM vulnerable_packages WHERE id IN (`+list+`)`, args, 0, func(row rowScanner) (id string, err error) {
			err = row.Scan(&id)
			known[id] = true
			return id, err
		}); err != nil {
			return fmt.Errorf("vulnerable_packages: %w", err)
		}
	}
	var added, found [][]any
	for _, p := range packages {
		if known[p.ID] {
			continue
		}
		known[p.ID] = true
		added = append(added, []any{p.ID, p.Package, p.Installed})
		for _, v := range p.Found {
			found = append(found, []any{p.ID, v.ID, p.Package, v.Severity, severityRank(v.Severity), v.Fixed, v.Pro, v.Since})
		}
	}
	if _, err := insertRows(ctx, tx, "vulnerable_packages", "id, package, installed", "ON CONFLICT DO NOTHING", added); err != nil {
		return err
	}
	_, err := insertRows(ctx, tx, "package_vulnerabilities", "package_id, vulnerability, package, severity, severity_rank, fixed, pro, since_unix",
		"ON CONFLICT DO NOTHING", found)
	return err
}

// What the host has to restart before the repair of a package takes effect.
const (
	WaitsForHost     = "host"
	WaitsForServices = "services"
)

// VulnerabilityWait is a repair that takes effect only after a restart.
type VulnerabilityWait struct {
	// Waits is WaitsForHost, WaitsForServices, or empty for no longer.
	Waits    string
	Services []string
}

func servicesOf(stored string) []string {
	return slices.Collect(strings.FieldsFuncSeq(stored, func(c rune) bool { return c == '\n' }))
}

// HostPackages returns those of names that a host has installed with
// vulnerabilities, and what it waits for with the others.
func (r *VulnerabilitiesRepo) HostPackages(ctx context.Context, hostID string, names []string) ([]*VulnerablePackage, *VulnerabilityWait, error) {
	list, args := inList(names)
	byID, wait := map[string]*VulnerablePackage{}, &VulnerabilityWait{}
	var out []*VulnerablePackage
	_, err := queryRows(ctx, r.db, `SELECT k.id, k.package, k.installed, h.waits, h.services, v.vulnerability, v.severity, v.fixed, v.pro, v.since_unix
		  FROM host_vulnerable_packages h JOIN vulnerable_packages k ON k.id = h.package_id JOIN package_vulnerabilities v ON v.package_id = k.id
		 WHERE h.host_id = ? AND k.package IN (`+list+`) ORDER BY k.package, v.vulnerability`, append([]any{hostID}, args...), 0,
		func(row rowScanner) (n int, err error) {
			var p VulnerablePackage
			var v PackageVulnerability
			var waits, services string
			if err := row.Scan(&p.ID, &p.Package, &p.Installed, &waits, &services, &v.ID, &v.Severity, &v.Fixed, &v.Pro, &v.Since); err != nil {
				return 0, err
			}
			if waits != "" {
				wait.Waits, wait.Services = waits, servicesOf(services)
				return 0, nil
			}
			if byID[p.ID] == nil {
				byID[p.ID] = &p
				out = append(out, &p)
			}
			byID[p.ID].Found = append(byID[p.ID].Found, v)
			return 0, nil
		})
	if err != nil {
		return nil, nil, fmt.Errorf("host_vulnerable_packages: of a host: %w", err)
	}
	return out, wait, nil
}

// SaveWait stores what a host waits for with the packages names. repaired are the
// versions that an update replaced, with the vulnerabilities that it repaired;
// what waited before waits for the same now.
func (r *VulnerabilitiesRepo) SaveWait(ctx context.Context, host *Host, names []string, repaired []*VulnerablePackage, w VulnerabilityWait) error {
	list, args := inList(names)
	services := strings.Join(w.Services, "\n")
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		of := ` WHERE host_id = ? AND waits <> '' AND package_id IN (SELECT id FROM vulnerable_packages WHERE package IN (` + list + `))`
		args = append([]any{host.ID}, args...)
		if w.Waits == "" {
			//nolint:gosec // G202: placeholders only
			_, err := tx.ExecContext(ctx, `DELETE FROM host_vulnerable_packages`+of, args...)
			return err
		}
		//nolint:gosec // G202: placeholders only
		if _, err := tx.ExecContext(ctx, `UPDATE host_vulnerable_packages SET waits = ?, services = ?`+of, append([]any{w.Waits, services}, args...)...); err != nil {
			return err
		}
		ids, links := make([]string, len(repaired)), make([][]any, len(repaired))
		for i, p := range repaired {
			ids[i], links[i] = p.ID, []any{host.ID, p.ID, host.ProjectID, w.Waits, services, host.BootTimeUnix}
		}
		if err := saveVulnerablePackages(ctx, tx, repaired, ids); err != nil {
			return err
		}
		_, err := insertRows(ctx, tx, "host_vulnerable_packages", "host_id, package_id, project_id, waits, services, boot_time_unix", "ON CONFLICT DO NOTHING", links)
		return err
	})
}

// EndWaits ends those of hosts that were restarted since. The boot time that a
// host reports moves by some seconds. One that was not known when the wait began
// is the first that the host reports then.
func (r *VulnerabilitiesRepo) EndWaits(ctx context.Context) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		for _, q := range []string{
			`UPDATE host_vulnerable_packages SET boot_time_unix = COALESCE((SELECT boot_time_unix FROM hosts WHERE hosts.id = host_vulnerable_packages.host_id), 0)
				WHERE waits <> '' AND boot_time_unix = 0`,
			`DELETE FROM host_vulnerable_packages WHERE waits <> '' AND boot_time_unix > 0 AND EXISTS (
				SELECT 1 FROM hosts WHERE hosts.id = host_vulnerable_packages.host_id AND hosts.boot_time_unix >= host_vulnerable_packages.boot_time_unix + 60)`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("host_vulnerable_packages: restarted: %w", err)
			}
		}
		return nil
	})
}

// DeleteUnused deletes the packages that no host has any more.
func (r *VulnerabilitiesRepo) DeleteUnused(ctx context.Context) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM vulnerable_packages WHERE NOT EXISTS (
		SELECT 1 FROM host_vulnerable_packages h WHERE h.package_id = vulnerable_packages.id)`); err != nil {
		return fmt.Errorf("vulnerable_packages: %w", err)
	}
	return nil
}

// TurnOff deletes everything but the marks in expected_problems.
func (r *VulnerabilitiesRepo) TurnOff(ctx context.Context) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM host_vulnerable_packages`, `DELETE FROM vulnerable_packages`, `DELETE FROM vulnerability_data`, `DELETE FROM vulnerability_sources`,
			`UPDATE host_vulnerability_checks SET state = '` + VulnerabilitiesOff + `', packages = 0, unknown = 0, basis = '' WHERE state <> '` + VulnerabilitiesOff + `'`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("vulnerabilities: turn off: %w", err)
			}
		}
		return nil
	})
}

// VulnerabilityFilter selects the vulnerabilities of a project's hosts. Empty
// fields match everything.
type VulnerabilityFilter struct {
	ProjectID, HostID string
	// Package and Vulnerability are exact, Query is a case-insensitive part of
	// either.
	Package, Vulnerability, Query string
	Severities                    []string
	// Repaired: only those that a version repairs, without Ubuntu Pro.
	Repaired bool
	// NoKernel leaves out the kernel, which has more than all the rest.
	NoKernel bool
	Scope    AlertScope
	SortOpts
}

// hostVulnerabilities has them as host_problems has problems.
const hostVulnerabilities = `(SELECT h.host_id, h.project_id, h.package_id, 'vulnerabilities' AS kind, v.package AS item, v.vulnerability AS problem,
	v.severity, v.severity_rank, v.fixed, v.pro, v.since_unix, h.waits, h.services
	FROM host_vulnerable_packages h JOIN package_vulnerabilities v ON v.package_id = h.package_id)`

// kernelPackages are what the distributions build kernels from.
const kernelPackages = `(k.package = 'kernel' OR k.package = 'linux' OR k.package LIKE 'linux-%' AND k.package NOT LIKE 'linux-firmware%')`

// comparedHosts are the hosts l of a project that are in use, as long as the
// policy in effect compares them.
const comparedHosts = ` FROM (SELECT hosts.*, hosts.id AS host_id FROM hosts WHERE project_id = ? AND archived_at IS NULL AND approval_status = 'approved') l` + policyJoin + `
	JOIN hosts ON hosts.id = l.host_id WHERE ` + vulnerabilitiesOn

const vulnerabilitiesOn = `COALESCE(hp.mode, pp.mode, '') <> '` + InventoryModeDisabled + `' AND COALESCE(hp.collect_vulnerabilities, pp.collect_vulnerabilities, 1) = 1`

// Vulnerability is one in a package, on all hosts that have it.
type Vulnerability struct {
	ID, Package string
	// Severity is the worst: releases of a distribution can rate it differently.
	Severity string
	Hosts    int
	// Expected is on how many of them it is marked, by Mark if it is one for all.
	Expected int
	Mark     *ExpectedProblem
	// Installed and Fixed are one of Versions and Fixes, Pro a repair that needs
	// Ubuntu Pro. Unfixed: on how many hosts no version repairs it, of which OnlyPro
	// have such a one.
	Installed, Fixed, Pro string
	Versions, Fixes       int
	Unfixed, OnlyPro      int
	// Waiting is how many of the hosts have the repair, but need a restart.
	Waiting int
	Since   int64
}

// hosts is a SELECT of cols of the hosts that match f.
func (f VulnerabilityFilter) hosts(reach HostReach, cols string) (string, []any) {
	q, args := equal(`SELECT `+cols+comparedHosts, []any{f.ProjectID}, "l.host_id", f.HostID)
	scope, scopeArgs := f.Scope.within(reach)
	return q + scope, append(args, scopeArgs...)
}

// matching starts a SELECT with the packages k that match f and on how many
// hosts each is, and has the condition on their vulnerabilities v. Hosts are
// counted first: they are many, versions are few.
func (f VulnerabilityFilter) matching(reach HostReach) (with string, args []any, where string, whereArgs []any) {
	hosts, args := f.hosts(reach, "l.host_id")
	args = append(args, f.ProjectID)
	packages, args := equal("", args, "k.package", f.Package)
	if f.NoKernel {
		packages += ` AND NOT ` + kernelPackages
	}
	// The hosts come first: a join of each link with its host takes ten times as long.
	with = `WITH on_hosts AS (SELECT k.id, k.package, k.installed, h.hosts, h.waiting FROM vulnerable_packages k
		JOIN (SELECT package_id, COUNT(*) AS hosts, SUM(CASE WHEN waits = '' THEN 0 ELSE 1 END) AS waiting FROM host_vulnerable_packages WHERE host_id IN (` + hosts + `) AND project_id = ? GROUP BY package_id) h
		  ON h.package_id = k.id` + packages + `)`
	where, whereArgs = equal("", nil, "v.vulnerability", f.Vulnerability)
	where, whereArgs = anyLike(where, whereArgs, f.Query, []string{"v.package", "v.vulnerability"})
	if len(f.Severities) > 0 {
		list, vals := inList(f.Severities)
		where, whereArgs = where+` AND v.severity IN (`+list+`)`, append(whereArgs, vals...)
	}
	if f.Repaired {
		where += ` AND v.fixed <> ''`
	}
	return with, args, where, whereArgs
}

// markedEverywhere adds the mark e for every host of the project.
const markedEverywhere = ` LEFT JOIN expected_problems e ON e.project_id = ? AND e.kind = 'vulnerabilities' AND e.item = v.package AND e.problem = v.vulnerability
	AND e.host_id = '' AND e.severity_rank <= v.severity_rank`

// grouped is a SELECT of the vulnerabilities that match f, one row for each.
func (f VulnerabilityFilter) grouped(reach HostReach) (string, []any) {
	with, args, where, whereArgs := f.matching(reach)
	marked, marks := equal(` WHERE e.project_id = ? AND e.kind = 'vulnerabilities' AND e.host_id <> ''`, []any{f.ProjectID}, "e.host_id", f.HostID)
	reached, reachArgs := reach.ofRows("e")
	marked, marks = marked+reached, append(marks, reachArgs...)
	args = append(append(append(args, marks...), f.ProjectID), whereArgs...)
	return with + `, marked AS (SELECT v.item, v.problem, COUNT(*) AS hosts
			FROM expected_problems e JOIN ` + hostVulnerabilities + ` v ON v.host_id = e.host_id AND v.item = e.item AND v.problem = e.problem
			 AND e.severity_rank <= v.severity_rank` + marked + ` GROUP BY v.item, v.problem)
		SELECT v.vulnerability || ' ' || v.package AS id, v.vulnerability, v.package, MIN(v.severity_rank) AS severity_rank, SUM(o.hosts) AS hosts,
			SUM(CASE WHEN e.kind IS NULL THEN 0 ELSE o.hosts END) + COALESCE(MAX(m.hosts), 0) AS expected, MAX(v.since_unix) AS since_unix
		  FROM on_hosts o JOIN package_vulnerabilities v ON v.package_id = o.id` + markedEverywhere + `
		  LEFT JOIN marked m ON m.item = v.package AND m.problem = v.vulnerability
		 WHERE 1 = 1` + where + ` GROUP BY v.package, v.vulnerability`, args
}

// List returns one page of the vulnerabilities, the worst first and of those the
// ones on most hosts. Those that are marked on every host are left out unless
// expected is set.
func (r *VulnerabilitiesRepo) List(ctx context.Context, reach HostReach, f VulnerabilityFilter, expected bool, page PageOpts) ([]*Vulnerability, string, error) {
	by, err := pickOrder(f.SortOpts,
		listOrder{name: "severity", expr: "worst", parse: anyKey(keyInt)},
		listOrder{name: "hosts", expr: "hosts", parse: anyKey(keyInt)},
		listOrder{name: "since", expr: "since_unix", parse: anyKey(keyInt)})
	if err != nil {
		return nil, "", err
	}
	grouped, args := f.grouped(reach)
	q := `SELECT * FROM (SELECT g.*, g.severity_rank * 1000000000 - g.hosts AS worst FROM (` + grouped + `) g) found WHERE 1 = 1`
	if !expected {
		q += ` AND expected < hosts`
	}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q, args = q+` AND `+after, append(args, afterArgs...)
	}
	type row struct {
		*Vulnerability
		id    string
		worst int64
	}
	rows, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(), func(s rowScanner) (row, error) {
		out, rank := row{Vulnerability: &Vulnerability{}}, 0
		err := s.Scan(&out.id, &out.ID, &out.Package, &rank, &out.Hosts, &out.Expected, &out.Since, &out.worst)
		out.Severity, out.Expected = severityOf(rank), min(out.Expected, out.Hosts)
		return out, err
	}, func(v row) []string {
		switch by.name {
		case "hosts":
			return by.cursor(intKey(int64(v.Hosts)), v.id)
		case "since":
			return by.cursor(intKey(v.Since), v.id)
		}
		return by.cursor(intKey(v.worst), v.id)
	})
	if err != nil {
		return nil, "", fmt.Errorf("vulnerabilities: list: %w", err)
	}
	out, byID := make([]*Vulnerability, len(rows)), map[string]*Vulnerability{}
	for i, v := range rows {
		out[i], byID[v.id] = v.Vulnerability, v.Vulnerability
	}
	return out, next, r.versions(ctx, reach, f, byID)
}

// versions adds to each of found, by id and package, what its hosts have
// installed, what repairs it, and the mark that covers it.
func (r *VulnerabilitiesRepo) versions(ctx context.Context, reach HostReach, f VulnerabilityFilter, found map[string]*Vulnerability) error {
	if len(found) == 0 {
		return nil
	}
	ids := make([]string, 0, len(found))
	for _, v := range found {
		ids = append(ids, v.ID)
	}
	with, args, where, whereArgs := f.matching(reach)
	list, vals := inList(ids)
	args = append(append(append(args, f.ProjectID), whereArgs...), vals...)
	if _, err := queryRows(ctx, r.db, with+` SELECT v.vulnerability || ' ' || v.package, MAX(o.installed), COUNT(DISTINCT o.installed), MAX(v.fixed), COUNT(DISTINCT NULLIF(v.fixed, '')),
			SUM(CASE WHEN v.fixed = '' THEN o.hosts ELSE 0 END), SUM(CASE WHEN v.fixed = '' AND v.pro <> '' THEN o.hosts ELSE 0 END),
			MAX(v.pro), SUM(o.waiting), COUNT(e.kind), COALESCE(MAX(e.note), ''), COALESCE(MAX(e.marked_by), ''), COALESCE(MAX(e.marked_at_unix), 0)
		  FROM package_vulnerabilities v JOIN on_hosts o ON o.id = v.package_id`+markedEverywhere+`
		 WHERE 1 = 1`+where+` AND v.vulnerability IN (`+list+`) GROUP BY v.package, v.vulnerability`, args, 0, func(row rowScanner) (n int, err error) {
		var id string
		var v Vulnerability
		var e ExpectedProblem
		if err := row.Scan(&id, &v.Installed, &v.Versions, &v.Fixed, &v.Fixes, &v.Unfixed, &v.OnlyPro, &v.Pro, &v.Waiting, &n, &e.Note, &e.MarkedBy, &e.MarkedAt); err != nil {
			return 0, err
		}
		if to := found[id]; to != nil {
			to.Installed, to.Versions, to.Fixed, to.Fixes, to.Unfixed, to.OnlyPro, to.Pro, to.Waiting = v.Installed, v.Versions, v.Fixed, v.Fixes, v.Unfixed, v.OnlyPro, v.Pro, v.Waiting
			if n > 0 {
				to.Mark = &e
			}
		}
		return 0, nil
	}); err != nil {
		return fmt.Errorf("vulnerabilities: versions: %w", err)
	}
	if f.HostID == "" {
		return nil
	}
	return r.hostMarks(ctx, f.HostID, found)
}

// hostMarks adds the marks that are for this host alone.
func (r *VulnerabilitiesRepo) hostMarks(ctx context.Context, hostID string, found map[string]*Vulnerability) error {
	_, err := queryRows(ctx, r.db, `SELECT problem || ' ' || item, note, marked_by, marked_at_unix FROM expected_problems WHERE kind = 'vulnerabilities' AND host_id = ?`,
		[]any{hostID}, 0, func(row rowScanner) (n int, err error) {
			var id string
			e := &ExpectedProblem{HostID: hostID}
			if err := row.Scan(&id, &e.Note, &e.MarkedBy, &e.MarkedAt); err != nil {
				return 0, err
			}
			if v := found[id]; v != nil && v.Expected > 0 {
				v.Mark = e
			}
			return 0, nil
		})
	if err != nil {
		return fmt.Errorf("expected_problems: %w", err)
	}
	return nil
}

// severityOf is the severity with that severityRank.
func severityOf(rank int) string {
	all := []string{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo, ""}
	return all[min(rank, len(all)-1)]
}

// VulnerablePackageCount is how many vulnerabilities a package has.
type VulnerablePackageCount struct {
	Package    string
	Severities SeverityCounts
	Total      int
}

// VulnerabilityCounts are over all pages of a list.
type VulnerabilityCounts struct {
	Severities SeverityCounts
	Total      int
	// Expected are marked on every host that has them and in none of the others.
	Expected int
	// Packages have some, those with the worst first.
	Packages []VulnerablePackageCount
}

// Count counts the vulnerabilities that match f.
func (r *VulnerabilitiesRepo) Count(ctx context.Context, reach HostReach, f VulnerabilityFilter) (*VulnerabilityCounts, error) {
	grouped, args := f.grouped(reach)
	out := &VulnerabilityCounts{}
	at := map[string]int{}
	_, err := queryRows(ctx, r.db, `SELECT package, severity_rank, CASE WHEN expected < hosts THEN 0 ELSE 1 END AS marked, COUNT(*)
		FROM (`+grouped+`) g GROUP BY package, severity_rank, CASE WHEN expected < hosts THEN 0 ELSE 1 END ORDER BY severity_rank, COUNT(*) DESC, package`, args, 0,
		func(row rowScanner) (n int, err error) {
			var name string
			var rank, marked int
			if err := row.Scan(&name, &rank, &marked, &n); err != nil {
				return 0, err
			}
			if marked == 1 {
				out.Expected += n
				return n, nil
			}
			i, there := at[name]
			if !there {
				i = len(out.Packages)
				at[name], out.Packages = i, append(out.Packages, VulnerablePackageCount{Package: name})
			}
			p := &out.Packages[i]
			p.Total += n
			out.Total += n
			if c := p.Severities.of(severityOf(rank)); c != nil {
				*c += n
				*out.Severities.of(severityOf(rank)) += n
			}
			return n, nil
		})
	if err != nil {
		return nil, fmt.Errorf("vulnerabilities: count: %w", err)
	}
	return out, nil
}

// VulnerableHost is a host with a vulnerability.
type VulnerableHost struct {
	HostID, Hostname      string
	Installed, Fixed, Pro string
	Severity              string
	Since                 int64
	Expected              *ExpectedProblem
	// Wait: the repair is there and needs a restart, Installed is the old version.
	Wait VulnerabilityWait
}

// Hosts returns one page of the hosts that have f.Vulnerability in f.Package, by
// name.
func (r *VulnerabilitiesRepo) Hosts(ctx context.Context, reach HostReach, f VulnerabilityFilter, page PageOpts) ([]*VulnerableHost, string, error) {
	hosts, args := f.hosts(reach, `l.host_id, l.project_id, COALESCE(NULLIF(l.primary_alias, ''), l.hostname, '') AS hostname`)
	args = append(args, f.Package, f.Vulnerability)
	q := `SELECT * FROM (SELECT p.host_id AS id, o.hostname, k.installed, p.fixed, p.pro, p.severity, p.since_unix,
			p.waits, p.services, e.host_id AS marked_on, COALESCE(e.note, ''), COALESCE(e.marked_by, ''), COALESCE(e.marked_at_unix, 0)
		  FROM (` + hosts + `) o JOIN ` + hostVulnerabilities + ` p ON p.host_id = o.host_id AND p.item = ? AND p.problem = ?
		  JOIN vulnerable_packages k ON k.id = p.package_id` + expectedJoin + `) found`
	by := listOrder{name: "name", expr: "hostname", parse: anyKey(func(s string) (string, error) { return s, nil })}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q, args = q+` WHERE `+after, append(args, afterArgs...)
	}
	out, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(), func(s rowScanner) (*VulnerableHost, error) {
		h, mark, e, services := &VulnerableHost{}, sql.NullString{}, ExpectedProblem{}, ""
		err := s.Scan(&h.HostID, &h.Hostname, &h.Installed, &h.Fixed, &h.Pro, &h.Severity, &h.Since, &h.Wait.Waits, &services, &mark, &e.Note, &e.MarkedBy, &e.MarkedAt)
		if mark.Valid {
			e.HostID = mark.String
			h.Expected = &e
		}
		h.Wait.Services = servicesOf(services)
		return h, err
	}, func(h *VulnerableHost) []string { return by.cursor(h.Hostname, h.HostID) })
	if err != nil {
		return nil, "", fmt.Errorf("vulnerabilities: hosts: %w", err)
	}
	return out, next, nil
}

// States counts the hosts of a project by the state of their comparison, without
// those that the policy leaves out.
func (r *VulnerabilitiesRepo) States(ctx context.Context, reach HostReach, projectID string) (map[string]int, error) {
	reached, reachArgs := reach.ofHosts()
	out := map[string]int{}
	_, err := queryRows(ctx, r.db, `SELECT COALESCE(c.state, '`+VulnerabilitiesNever+`') AS state, COUNT(*)
		  FROM (SELECT l.host_id`+comparedHosts+reached+`) h LEFT JOIN host_vulnerability_checks c ON c.host_id = h.host_id
		 GROUP BY COALESCE(c.state, '`+VulnerabilitiesNever+`')`, append([]any{projectID}, reachArgs...), 0,
		func(row rowScanner) (n int, err error) {
			var state string
			err = row.Scan(&state, &n)
			out[state] = n
			return n, err
		})
	if err != nil {
		return nil, fmt.Errorf("host_vulnerability_checks: %w", err)
	}
	return out, nil
}

// HostVulnerability is one that an installed version has, that a newer one
// repairs and that nobody expects.
type HostVulnerability struct {
	Package, ID, Severity string
	// Since is when it became known, or its repair.
	Since int64
}

// OfHost returns them for a host, the worst first and of those the newest.
func (r *VulnerabilitiesRepo) OfHost(ctx context.Context, hostID string) ([]HostVulnerability, error) {
	out, err := queryRows(ctx, r.db, `SELECT p.item, p.problem, p.severity, p.since_unix FROM `+hostVulnerabilities+` p`+expectedJoin+`
		WHERE p.host_id = ? AND p.fixed <> '' AND p.waits = '' AND e.host_id IS NULL ORDER BY p.severity_rank, p.since_unix DESC, p.problem DESC, p.item`, []any{hostID}, 0,
		func(row rowScanner) (v HostVulnerability, err error) {
			err = row.Scan(&v.Package, &v.ID, &v.Severity, &v.Since)
			return v, err
		})
	if err != nil {
		return nil, fmt.Errorf("vulnerabilities: of a host: %w", err)
	}
	return out, nil
}

// HostVulnerablePackage is a package of a host with a vulnerability.
type HostVulnerablePackage struct{ HostID, Hostname, Package, Severity string }

// OnHosts returns up to limit packages of hosts with a vulnerability that matches
// f in the installed version, the worst first, how many there are and on how many hosts. Marks for one
// host alone do not count here.
func (r *VulnerabilitiesRepo) OnHosts(ctx context.Context, reach HostReach, f VulnerabilityFilter, limit int) (out []HostVulnerablePackage, total, hosts int, err error) {
	with, args, where, whereArgs := f.matching(reach)
	on, onArgs := f.hosts(reach, `l.host_id, COALESCE(NULLIF(l.primary_alias, ''), l.hostname, '') AS hostname`)
	args = append(append(append(args, f.ProjectID), whereArgs...), onArgs...)
	q := with + `, wanted AS (SELECT o.id, o.package, MIN(v.severity_rank) AS severity_rank FROM on_hosts o JOIN package_vulnerabilities v ON v.package_id = o.id` + markedEverywhere + `
		 WHERE e.kind IS NULL` + where + ` GROUP BY o.id, o.package)
		SELECT h.host_id, h.hostname, w.package, w.severity_rank FROM wanted w JOIN host_vulnerable_packages p ON p.package_id = w.id AND p.waits = '' JOIN (` + on + `) h ON h.host_id = p.host_id`
	if err = r.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT host_id) FROM (`+q+`) found`, args...).Scan(&total, &hosts); err != nil {
		return nil, 0, 0, fmt.Errorf("vulnerabilities: on hosts: %w", err)
	}
	out, err = queryRows(ctx, r.db, q+` ORDER BY w.severity_rank, h.hostname, w.package, h.host_id LIMIT ?`, append(args, limit), 0,
		func(row rowScanner) (p HostVulnerablePackage, err error) {
			var rank int
			err = row.Scan(&p.HostID, &p.Hostname, &p.Package, &rank)
			p.Severity = severityOf(rank)
			return p, err
		})
	if err != nil {
		return nil, 0, 0, fmt.Errorf("vulnerabilities: on hosts: %w", err)
	}
	return out, total, hosts, nil
}
