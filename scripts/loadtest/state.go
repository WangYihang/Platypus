package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // the "pgx" driver

	"github.com/WangYihang/Platypus/internal/storage"
)

// mostPeople are the users every data set has.
const mostPeople = 25

// state is a data set that runs start from: a server's data directory and
// database after a year, and the identities of its agents.
type state struct {
	Trust      trust       `json:"trust"`
	Project    string      `json:"project"`
	Days       int         `json:"days"`
	Identities []identity  `json:"identities"`
	Hosts      []string    `json:"hosts"`
	Enrolled   float64     `json:"enrolled_seconds"`
	Tables     []tableSize `json:"tables"`
}

type tableSize struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// place is where a data set, or a run's copy of it, lies.
type place struct {
	dir string
	// dsn is empty for SQLite.
	dsn string
}

func (p place) data() string { return filepath.Join(p.dir, "data") }

func (p place) open() (*storage.DB, error) {
	if p.dsn == "" {
		return storage.Open(filepath.Join(p.data(), "platypus.db"))
	}
	return storage.OpenURL(p.dsn)
}

func (c config) place(name string) (place, error) {
	p := place{dir: filepath.Join(c.dir, c.database+"-"+name)}
	if c.database == dbSQLite {
		return p, nil
	}
	u, err := url.Parse(c.postgres)
	if err != nil {
		return p, err
	}
	u.Path = "/perf_" + name
	q := u.Query()
	if q.Get("sslmode") == "" {
		q.Set("sslmode", "disable")
	}
	u.RawQuery = q.Encode()
	p.dsn = u.String()
	return p, nil
}

// createDatabase makes a PostgreSQL database anew, as a copy of from
// unless that is "". For SQLite there is nothing to do.
func (c config) createDatabase(ctx context.Context, name, from string) error {
	if c.database == dbSQLite {
		return nil
	}
	conn, err := sql.Open("pgx", c.postgres)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `DROP DATABASE IF EXISTS "perf_`+name+`" WITH (FORCE)`); err != nil {
		return err
	}
	create := `CREATE DATABASE "perf_` + name + `"`
	if from != "" {
		create += ` TEMPLATE "perf_` + from + `" STRATEGY FILE_COPY`
	}
	_, err = conn.ExecContext(ctx, create)
	return err
}

func webClient() *http.Client {
	//nolint:gosec // G402: the server on this machine signs its own certificate
	return &http.Client{Transport: &http.Transport{ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
}

func personName(i int) string { return fmt.Sprintf("person%02d", i) }

// prepare returns the data set for c, which it makes when there is none.
// PostgreSQL gets a copy of SQLite's, so both hold the same.
func prepare(ctx context.Context, c config) (*state, error) {
	p, err := c.place(fmt.Sprint(c.hosts))
	if err != nil {
		return nil, err
	}
	file := filepath.Join(p.dir, "state.json")
	st := &state{Days: sizeFor(c.hosts).days}
	if raw, err := os.ReadFile(file); err == nil {
		return st, json.Unmarshal(raw, st)
	}
	fill := c.generate
	if c.database == dbPostgres {
		lite := c
		lite.database = dbSQLite
		if st, err = prepare(ctx, lite); err != nil {
			return nil, err
		}
		fill = lite.copyTo
	}
	say("no data for %s with %d hosts yet: making it, once", c.database, c.hosts)
	if err := os.RemoveAll(p.dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.data(), 0o700); err != nil {
		return nil, err
	}
	if err := c.createDatabase(ctx, fmt.Sprint(c.hosts), ""); err != nil {
		return nil, err
	}
	if err := fill(ctx, p, st); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	return st, os.WriteFile(file, raw, 0o600)
}

func (c config) generate(ctx context.Context, p place, st *state) error {
	if err := enrolFleet(ctx, c, p, st); err != nil {
		return err
	}
	return writeHistory(ctx, p, st)
}

// copyTo fills the PostgreSQL database of to with the SQLite data of c.
func (c config) copyTo(ctx context.Context, to place, st *state) error {
	from, err := c.place(fmt.Sprint(c.hosts))
	if err != nil {
		return err
	}
	// The server's keys; its database is copied below.
	for _, name := range []string{"cert.pem", "key.pem"} {
		raw, err := os.ReadFile(filepath.Join(from.data(), name))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(to.data(), name), raw, 0o600); err != nil {
			return err
		}
	}
	src, err := from.open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := to.open()
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()
	restore, err := dropIndexes(ctx, dst)
	if err != nil {
		return err
	}
	if _, err := storage.CopySQLiteToPostgres(ctx, src, dst, storage.CopyOptions{}); err != nil {
		return err
	}
	say("building the indexes")
	if err := restore(); err != nil {
		return err
	}
	// Autovacuum gets to it within minutes on a real server.
	if _, err := dst.ExecContext(ctx, "VACUUM ANALYZE"); err != nil {
		return err
	}
	st.Tables, err = tableSizes(ctx, dst, dbPostgres)
	return err
}

// enrolFleet starts a new server and brings all agents to it, so that the
// server itself collects what a host has.
func enrolFleet(ctx context.Context, c config, p place, st *state) error {
	srv, err := startServer(c.server, p.data(), p.dsn, filepath.Join(p.dir, "server.log"))
	if err != nil {
		return err
	}
	defer func() { _ = srv.stop() }()
	if err := srv.ready(ctx); err != nil {
		return err
	}
	admin, err := signIn(ctx, webClient(), adminName)
	if err != nil {
		return err
	}
	var projects struct {
		Projects []struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"projects"`
	}
	if err := admin.do(ctx, http.MethodGet, "/api/v1/projects", nil, &projects); err != nil {
		return err
	}
	for _, pr := range projects.Projects {
		if pr.Slug == "default" {
			st.Project = pr.ID
		}
	}
	for i := range mostPeople {
		user := map[string]any{"username": personName(i), "password": password, "role": "admin", "account_password": password}
		if err := admin.do(ctx, http.MethodPost, "/api/v1/users", user, nil); err != nil {
			return err
		}
	}
	if err := admin.do(ctx, http.MethodGet, "/api/v1/install/trust", nil, &st.Trust); err != nil {
		return err
	}
	f, err := newFleet(serverAddr, st.Trust, nil)
	if err != nil {
		return err
	}
	begin := time.Now()
	if err := f.enrol(ctx, c.hosts, enrolToken); err != nil {
		return err
	}
	st.Enrolled, st.Identities = time.Since(begin).Seconds(), f.identities
	say("%d hosts enrolled in %.0f s; the server collects from them for the first time", c.hosts, st.Enrolled)
	f.start(8)
	defer f.halt()
	if err := f.settled(ctx, progress()); err != nil {
		return err
	}
	// The last collections are still being stored.
	if !pause(ctx, settle) {
		return ctx.Err()
	}
	return nil
}

// progress says how far a fleet is, every 30 seconds.
func progress() func(online, collected int) {
	last := time.Now()
	return func(online, collected int) {
		if time.Since(last) > 30*time.Second {
			last = time.Now()
			say("%d agents online, %d collected", online, collected)
		}
	}
}

func writeHistory(ctx context.Context, p place, st *state) error {
	db, err := p.open()
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	// One connection, tuned for writing: with the server's settings the
	// data of 1,000 hosts would take hours. The server sets WAL again.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `PRAGMA cache_size = -2000000; PRAGMA synchronous = OFF; PRAGMA journal_mode = MEMORY`); err != nil {
		return err
	}
	g := &history{db: db, now: time.Now().UTC(), days: st.Days, minuteDays: usageDays, log: say}
	for i := range mostPeople {
		u, err := db.Users().GetByUsername(ctx, personName(i))
		if err != nil {
			return err
		}
		g.users = append(g.users, u.ID)
	}
	for _, id := range st.Identities {
		h, err := db.Hosts().GetByAgentID(ctx, id.AgentID)
		if err != nil {
			return err
		}
		g.hosts = append(g.hosts, h)
		st.Hosts = append(st.Hosts, h.ID)
	}
	if err := g.write(ctx); err != nil {
		return err
	}
	// The sizes come from every page, in no order. That takes most of an
	// hour from a disk, and little once the file is in memory.
	if err := readAll(filepath.Join(p.data(), "platypus.db")); err != nil {
		return err
	}
	st.Tables, err = tableSizes(ctx, db, dbSQLite)
	return err
}

// dropIndexes removes the indexes that no constraint needs, and returns
// what builds them again: much quicker than adding row by row.
func dropIndexes(ctx context.Context, db *storage.DB) (restore func() error, err error) {
	rows, err := db.QueryContext(ctx, `SELECT format('DROP INDEX %I', c.relname), pg_get_indexdef(i.indexrelid) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relnamespace = 'public'::regnamespace AND NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conindid = i.indexrelid)`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var drop, create []string
	for rows.Next() {
		var d, c string
		if err := rows.Scan(&d, &c); err != nil {
			return nil, err
		}
		drop, create = append(drop, d), append(create, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	exec := func(statements []string) error {
		_, err := db.ExecContext(ctx, strings.Join(statements, ";\n"))
		return err
	}
	return func() error { return exec(create) }, exec(drop)
}

func readAll(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(io.Discard, f)
	return err
}

// tableSizes are the largest tables with their indexes.
func tableSizes(ctx context.Context, db *storage.DB, database string) ([]tableSize, error) {
	q := `SELECT m.tbl_name, SUM(s.pgsize) FROM dbstat s JOIN sqlite_master m ON m.name = s.name WHERE s.aggregate = TRUE GROUP BY 1 ORDER BY 2 DESC`
	if database == dbPostgres {
		q = `SELECT relname, pg_total_relation_size(oid) FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace ORDER BY 2 DESC`
	}
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []tableSize
	for rows.Next() {
		var t tableSize
		if err := rows.Scan(&t.Name, &t.Bytes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
