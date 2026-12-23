// Package pgtest gives tests throwaway PostgreSQL databases, so the
// storage suite (and anything else that wants to) runs on both backends.
//
// The PostgreSQL server comes from, in order:
//
//  1. PLATYPUS_TEST_POSTGRES_URL, a URL whose role may create databases,
//     e.g. postgres://postgres:secret@127.0.0.1:5432/postgres?sslmode=disable;
//  2. a throwaway container from the pinned Image when `docker info`
//     works;
//  3. otherwise the PostgreSQL run FAILS: the two backends must not drift,
//     so `go test` (and `task check`) never skips it silently. Machines
//     without Docker opt out explicitly with PLATYPUS_SKIP_POSTGRES=1,
//     which skips it with a loud warning.
//
// A package whose whole suite should run on both backends calls Main from
// its TestMain: the tests run on SQLite while the same test binary runs
// concurrently with PLATYPUS_TEST_DB=postgres, where each test gets its
// own database cloned from a migrated template and dropped when it ends.
// See docs/design/postgres.md.
package pgtest

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver for the admin connection
)

// Image is the pinned PostgreSQL server image the harness starts.
// Override with PLATYPUS_TEST_POSTGRES_IMAGE.
const Image = "postgres:17"

// Environment variables the harness reads.
const (
	EnvBackend = "PLATYPUS_TEST_DB"
	EnvURL     = "PLATYPUS_TEST_POSTGRES_URL"
	EnvSkip    = "PLATYPUS_SKIP_POSTGRES"
	EnvImage   = "PLATYPUS_TEST_POSTGRES_IMAGE"
)

const testPassword = "platypus-test"

var (
	once      sync.Once
	adminURL  string
	targetErr error
	container string

	templateOnce sync.Once
	templateName string
	templateErr  error
)

// Enabled reports whether this test process targets PostgreSQL.
func Enabled() bool { return os.Getenv(EnvBackend) == "postgres" }

// Skipped reports whether the PostgreSQL run is explicitly opted out of
// with PLATYPUS_SKIP_POSTGRES=1 (and this process does not target
// PostgreSQL itself).
func Skipped() bool { return os.Getenv(EnvSkip) == "1" && !Enabled() }

func skipWarning() string {
	return "WARNING: " + EnvSkip + "=1: the PostgreSQL half of the storage suite is NOT running; " +
		"changes may break the PostgreSQL backend unnoticed. Unset it where Docker or " + EnvURL + " is available."
}

func noServer(err error) string {
	return fmt.Sprintf("FAIL: the storage suite must also run on PostgreSQL, but no server is available: %v. "+
		"Make `docker info` work (the harness starts %s itself), set %s, or opt out with %s=1.",
		err, Image, EnvURL, EnvSkip)
}

// Main runs the package's tests and exits. In a default (SQLite) process
// it also runs the same test binary with PLATYPUS_TEST_DB=postgres,
// concurrently with the SQLite tests, and prints its output afterwards;
// a PostgreSQL server that cannot be found or started fails the run
// unless PLATYPUS_SKIP_POSTGRES=1. With PLATYPUS_TEST_DB=postgres set by
// the caller it runs the tests once, on PostgreSQL. Any container it
// started is removed before exiting. Use it as
// `func TestMain(m *testing.M) { pgtest.Main(m) }`.
func Main(m *testing.M) {
	var pg *pgRun
	pgErr := 0
	switch {
	case Enabled():
	case Skipped():
		fmt.Fprintln(os.Stderr, skipWarning())
	default:
		var err error
		if pg, err = startPostgresRun(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			pgErr = 1
		}
	}
	code := m.Run()
	if pg != nil {
		code = max(code, pg.wait())
	}
	Cleanup()
	os.Exit(max(code, pgErr))
}

// pgRun is the PostgreSQL run of this test binary, running in the
// background while the SQLite tests run.
type pgRun struct {
	cmd  *exec.Cmd
	out  bytes.Buffer
	done chan error
}

func startPostgresRun() (*pgRun, error) {
	u, err := resolve()
	if err != nil {
		return nil, errors.New(noServer(err))
	}
	r := &pgRun{done: make(chan error, 1)}
	r.cmd = exec.Command(os.Args[0], os.Args[1:]...) //nolint:gosec // G204: re-running this test binary
	r.cmd.Env = append(os.Environ(), EnvBackend+"=postgres", EnvURL+"="+u)
	r.cmd.Stdout, r.cmd.Stderr = &r.out, &r.out
	if err := r.cmd.Start(); err != nil {
		return nil, fmt.Errorf("FAIL: start the PostgreSQL run: %w", err)
	}
	go func() { r.done <- r.cmd.Wait() }()
	return r, nil
}

// wait prints the PostgreSQL run's output and returns its exit code.
func (r *pgRun) wait() int {
	err := <-r.done
	fmt.Println("=== PostgreSQL run (PLATYPUS_TEST_DB=postgres)")
	_, _ = os.Stdout.Write(r.out.Bytes())
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return max(ee.ExitCode(), 1)
	default:
		fmt.Fprintf(os.Stderr, "FAIL: PostgreSQL run: %v\n", err)
		return 1
	}
}

// Cleanup removes the container this process started, if any, or else the
// template on the server it was given. Packages that use AdminURL without
// Main call it after m.Run.
func Cleanup() {
	switch {
	case container != "":
		_ = exec.Command("docker", "rm", "-f", container).Run() //nolint:gosec // G204: id from docker run
	case templateName != "":
		if err := drop(templateName); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
}

// AdminURL returns the server URL, starting a container if needed. A
// missing server fails the test unless PLATYPUS_SKIP_POSTGRES=1, which
// skips it with a warning.
func AdminURL(tb testing.TB) string {
	tb.Helper()
	if Skipped() {
		tb.Skip(skipWarning())
	}
	u, err := resolve()
	if err != nil {
		tb.Fatal(noServer(err))
	}
	return u
}

func resolve() (string, error) {
	once.Do(func() {
		if u := os.Getenv(EnvURL); u != "" {
			adminURL = u
			targetErr = ping(context.Background(), u)
			return
		}
		adminURL, targetErr = startContainer()
	})
	return adminURL, targetErr
}

func startContainer() (string, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return "", fmt.Errorf("docker not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "docker", "info").CombinedOutput(); err != nil {
		return "", fmt.Errorf("docker info failed: %s", firstLine(out, err))
	}
	image := os.Getenv(EnvImage)
	if image == "" {
		image = Image
	}
	// fsync off and a tmpfs data directory: a test server, not a
	// durable one.
	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "-p", "127.0.0.1::5432", //nolint:gosec // G204: fixed args + pinned image
		"-e", "POSTGRES_PASSWORD="+testPassword, "--tmpfs", "/var/lib/postgresql/data",
		image, "-c", "fsync=off", "-c", "full_page_writes=off", "-c", "max_connections=300").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker run %s: %s", image, firstLine(out, err))
	}
	container = strings.TrimSpace(string(out))
	out, err = exec.CommandContext(ctx, "docker", "port", container, "5432/tcp").Output() //nolint:gosec // G204: id from docker run
	if err != nil {
		return "", fmt.Errorf("docker port: %w", err)
	}
	hostPort := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	u := "postgres://postgres:" + testPassword + "@" + hostPort + "/postgres?sslmode=disable"
	return u, waitReady(ctx, u)
}

// waitReady polls until the server accepts TCP connections. The image's
// first-start initialisation listens on its Unix socket only, so a TCP
// answer means the final server is up.
func waitReady(ctx context.Context, u string) error {
	for {
		err := ping(ctx, u)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("postgres not ready: %w (last error: %v)", ctx.Err(), err)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func ping(ctx context.Context, u string) error {
	db, err := sql.Open("pgx", u)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return db.PingContext(pctx)
}

// WithDatabase returns base with its database name replaced by name.
func WithDatabase(base, name string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("parse postgres url: %w", err)
	}
	u.Path = "/" + name
	return u.String(), nil
}

// Admin opens a plain connection to the server's maintenance database.
func Admin(tb testing.TB) *sql.DB {
	tb.Helper()
	db, err := sql.Open("pgx", AdminURL(tb))
	if err != nil {
		tb.Fatalf("pgtest: open admin connection: %v", err)
	}
	return db
}

// DatabaseExists reports whether a database called name exists.
func DatabaseExists(ctx context.Context, admin *sql.DB, name string) (bool, error) {
	var n int
	err := admin.QueryRowContext(ctx, `SELECT count(*) FROM pg_database WHERE datname = $1`, name).Scan(&n)
	return n > 0, err
}

// NewDatabase creates an empty database, or a copy of template when it is
// not empty, drops it when the test ends, and returns its URL.
func NewDatabase(tb testing.TB, template string) string {
	tb.Helper()
	admin := Admin(tb)
	defer func() { _ = admin.Close() }()

	name := "platypus_t_" + randomSuffix(tb)
	stmt := `CREATE DATABASE ` + Quote(name) //nolint:gosec // G202: generated name, quoted
	if template != "" {
		stmt += ` TEMPLATE ` + Quote(template)
	}
	if _, err := admin.Exec(stmt); err != nil {
		tb.Fatalf("pgtest: %s: %v", stmt, err)
	}
	tb.Cleanup(func() { Drop(tb, name) })

	u, err := WithDatabase(AdminURL(tb), name)
	if err != nil {
		tb.Fatal(err)
	}
	return u
}

// NewMigrated is NewDatabase with the schema in it: migrate sets up one
// database per process, given its URL, and each test gets a copy of that.
func NewMigrated(tb testing.TB, migrate func(url string) error) string {
	tb.Helper()
	server := AdminURL(tb)
	templateOnce.Do(func() {
		templateName = "platypus_tmpl_" + randomSuffix(tb)
		templateErr = createTemplate(server, templateName, migrate)
	})
	if templateErr != nil {
		tb.Fatalf("pgtest: template: %v", templateErr)
	}
	return NewDatabase(tb, templateName)
}

func createTemplate(server, name string, migrate func(url string) error) error {
	if err := adminExec(server, `CREATE DATABASE `+Quote(name)); err != nil {
		return err
	}
	u, err := WithDatabase(server, name)
	if err != nil {
		return err
	}
	return migrate(u)
}

// Drop removes a database, disconnecting anything still attached to it.
func Drop(tb testing.TB, name string) {
	tb.Helper()
	if err := drop(name); err != nil {
		tb.Error(err)
	}
}

func drop(name string) error {
	if err := adminExec(adminURL, `DROP DATABASE IF EXISTS `+Quote(name)+` WITH (FORCE)`); err != nil {
		return fmt.Errorf("pgtest: drop database %s: %w", name, err)
	}
	return nil
}

func adminExec(server, stmt string) error {
	admin, err := sql.Open("pgx", server)
	if err != nil {
		return err
	}
	defer func() { _ = admin.Close() }()
	_, err = admin.Exec(stmt)
	return err
}

func randomSuffix(tb testing.TB) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b[:])
}

// Quote quotes an identifier.
func Quote(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func firstLine(out []byte, err error) string {
	s := strings.TrimSpace(string(out))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return err.Error()
	}
	return s
}
