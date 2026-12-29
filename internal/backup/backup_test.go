package backup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	_ "github.com/WangYihang/Platypus/internal/storage/storagetest" // databases from a migrated template
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

const (
	password = "correct horse"
	kekA     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	kekB     = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func ask() (string, error) { return password, nil }

// newServer is a stopped server with a database and files.
func newServer(t *testing.T, kek string, files map[string]string) *config.Options {
	t.Helper()
	cfg := &config.Options{DataDir: t.TempDir(), CAKEK: kek}
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.SetState(context.Background(), "mark", "from "+kek[:1]), db.Close()); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		write(t, filepath.Join(cfg.DataDir, name), text)
	}
	return cfg
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// files are those of a data directory but the database, with their texts. The
// folder of the data that was there before is called "aside".
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), "platypus.db") {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if strings.HasPrefix(rel, "before-restore-") {
			_, rest, _ := strings.Cut(filepath.ToSlash(rel), "/")
			rel = "aside/" + rest
		}
		text, err := os.ReadFile(path)
		found[filepath.ToSlash(rel)] = string(text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func state(t *testing.T, cfg *config.Options) string {
	t.Helper()
	db, err := storage.OpenExisting(cfg.DatabaseDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var mark string
	if _, err := db.State(context.Background(), "mark", &mark); err != nil {
		t.Fatal(err)
	}
	return mark
}

func create(t *testing.T, cfg *config.Options, opts backup.CreateOptions) []byte {
	t.Helper()
	var out bytes.Buffer
	if _, err := backup.Create(context.Background(), cfg, opts, &out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func restore(cfg *config.Options, replace bool, data []byte) error {
	_, err := backup.Restore(context.Background(), cfg, backup.RestoreOptions{Password: ask, Replace: replace}, bytes.NewReader(data))
	return err
}

func equal(t *testing.T, got, want map[string]string) {
	t.Helper()
	for name := range got {
		if got[name] != want[name] {
			t.Errorf("%s: %q, want %q", name, got[name], want[name])
		}
	}
	for name := range want {
		if _, ok := got[name]; !ok {
			t.Errorf("%s is missing", name)
		}
	}
}

func TestRestoreOnAnEmptyServer(t *testing.T) {
	src := newServer(t, kekA, map[string]string{
		"cert.pem": "cert", "key.pem": "key", "ca.kek": "an old one",
		"plugin-artifacts/p/plugin.wasm": "wasm", "later/new": "a folder this version does not know",
		"recordings/a.cast": "cast", "release-cache/x": "x", "bootstrap.secret": "x", ".backup-1/platypus.db": "x",
		"vulnerabilities/alpine.zip": "copied", "vulnerabilities/downloaded/alpine.zip": "x",
	})
	data := create(t, src, backup.CreateOptions{Password: password})
	if bytes.Contains(data, []byte("backup.json")) {
		t.Fatal("not encrypted")
	}
	// The server makes its key itself, as in compose/quick.
	dst := &config.Options{DataDir: filepath.Join(t.TempDir(), "new"), CAKEKGenerate: true, CAKEKFile: filepath.Join(t.TempDir(), "ca.kek")}
	if err := restore(dst, false, data); err != nil {
		t.Fatal(err)
	}
	equal(t, files(t, dst.DataDir), map[string]string{
		"cert.pem": "cert", "key.pem": "key",
		"plugin-artifacts/p/plugin.wasm": "wasm", "later/new": "a folder this version does not know",
		"vulnerabilities/alpine.zip": "copied",
	})
	if got := state(t, dst); got != "from a" {
		t.Errorf("the database is %q", got)
	}
	if kek, _ := os.ReadFile(dst.CAKEKFile); string(kek) != kekA+"\n" {
		t.Errorf("ca.kek is %q", kek)
	}
}

func TestRestoreOnAUsedServer(t *testing.T) {
	src := newServer(t, kekA, map[string]string{"cert.pem": "cert", "releases/a": "old", "recordings/a": "old"})
	data := create(t, src, backup.CreateOptions{})
	write(t, filepath.Join(src.DataDir, "cert.pem"), "renewed")
	write(t, filepath.Join(src.DataDir, "releases/a"), "new")
	write(t, filepath.Join(src.DataDir, "recordings/b"), "new")
	// Left by a command that was killed.
	killed := filepath.Join(src.DataDir, ".backup-1")
	write(t, filepath.Join(killed, "half"), "copy")
	yesterday := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(killed, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}
	if err := restore(src, true, data); err != nil {
		t.Fatal(err)
	}
	// What the backup leaves out stays: without keys also the certificate.
	equal(t, files(t, src.DataDir), map[string]string{
		"cert.pem": "renewed", "releases/a": "old", "recordings/a": "old", "recordings/b": "new", "aside/releases/a": "new",
	})
}

// A session could have been ended since the backup.
func TestRestoreEndsSessionsAndLinksAndKeepsTokens(t *testing.T) {
	src := newServer(t, kekA, nil)
	db, err := storage.OpenExisting(src.DatabaseDSN())
	if err != nil {
		t.Fatal(err)
	}
	now, later, hash := time.Now(), time.Now().Add(time.Hour), optoken.Hash([]byte("secret"))
	if err := errors.Join(
		db.Users().Create(t.Context(), &user.User{ID: "u-1", Username: "ada", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}),
		db.AuthTokens().CreateSession(t.Context(), &storage.UserSession{TokenID: "session", SecretHash: hash, UserID: "u-1", CreatedAt: now, ExpiresAt: later, IdleExpiresAt: later}),
		db.AuthTokens().CreatePAT(t.Context(), &storage.PAT{TokenID: "token", SecretHash: hash, UserID: "u-1", Name: "ci", Scopes: []string{"hosts:read"}, Projects: storage.TokenProjects{All: true}, CreatedAt: now, ExpiresAt: later}),
		db.AccountLinks().Create(t.Context(), &storage.AccountLink{ID: "link", SecretHash: hash, Role: "viewer", MadeBy: "u-1", CreatedAt: now, ExpiresAt: later}, nil),
		db.Projects().Create(t.Context(), &storage.Project{ID: "p-1", Name: "Shop", Slug: "shop", CreatedAt: now, CreatedBy: "u-1"}),
		db.Displays().Create(t.Context(), &storage.DisplayLink{ID: "display", ProjectID: "p-1", SecretHash: hash, Name: "Hall", MadeBy: "u-1", CreatedAt: now}),
		db.Close(),
	); err != nil {
		t.Fatal(err)
	}
	dst := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	if err := restore(dst, false, create(t, src, backup.CreateOptions{Password: password})); err != nil {
		t.Fatal(err)
	}
	if db, err = storage.OpenExisting(dst.DatabaseDSN()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for id, c := range map[string]struct {
		kind optoken.Kind
		want string
	}{"session": {optoken.KindUserSession, "revoked"}, "token": {optoken.KindPAT, "success"}} {
		if _, got, _ := db.AuthTokens().Verify(t.Context(), id, []byte("secret"), c.kind, now); got != c.want {
			t.Errorf("%s: %s, want %s", id, got, c.want)
		}
	}
	// It may have been used or taken back since the backup.
	if links, err := db.AccountLinks().List(t.Context(), now); err != nil || len(links) != 0 {
		t.Errorf("links after the restore: %v, %v", links, err)
	}
	if _, err := db.Displays().Get(t.Context(), "display", now); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("display after the restore: %v", err)
	}
	// An older backup has no such table.
	if _, err := db.ExecContext(t.Context(), `DROP TABLE account_links`); err != nil {
		t.Fatal(err)
	}
	if err := db.AccountLinks().DeleteAll(t.Context()); err != nil {
		t.Error(err)
	}
}

func markOf(t *testing.T, kek string) string {
	t.Helper()
	mark, err := cryptobox.Mark(kek)
	if err != nil {
		t.Fatal(err)
	}
	return mark
}

// packed is a backup with these entries and their checksums.
func packed(t *testing.T, about string, entries ...[2]string) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	add := func(name, text string) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(text)), Mode: 0o600})
		_, _ = io.WriteString(tw, text)
	}
	sums := ""
	for _, e := range append([][2]string{{"backup.json", about}}, entries...) {
		add(e[0], e[1])
		sums += fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(e[1])), e[0])
	}
	add("SHA256SUMS", sums)
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// A backup says itself what it leaves out.
func TestRestoreReplacesNothingThatStays(t *testing.T) {
	about := `{"format":1,"schema":1,"kek":"` + markOf(t, kekA) + `","left_out":["cert.pem"]}`
	cfg := &config.Options{DataDir: t.TempDir(), CAKEK: kekA, DatabaseURL: "postgres://db/x"}
	before := map[string]string{"cert.pem": "own", "releases/a": "own"}
	for name, text := range before {
		write(t, filepath.Join(cfg.DataDir, name), text)
	}
	data := packed(t, about, [2]string{"files/releases/a", "other"}, [2]string{"keys/cert.pem", "other"})
	if err := restore(cfg, true, data); err == nil || !strings.Contains(err.Error(), "in the way") {
		t.Errorf("%v", err)
	}
	equal(t, files(t, cfg.DataDir), before)
}

// The server that was backed up had its database elsewhere, and beside its
// files the rest of an older one.
func TestRestoreTakesOnlyTheCopyOfTheDatabase(t *testing.T) {
	src := &config.Options{DataDir: t.TempDir(), CAKEK: kekA, DatabaseURL: "sqlite://" + filepath.Join(t.TempDir(), "x.db")}
	db, err := storage.Open(storage.SQLiteFile(src.DatabaseURL))
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(src.DataDir, "platypus.db-wal"), "old")
	dst := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	if err := restore(dst, false, create(t, src, backup.CreateOptions{Password: password})); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst.DBPath() + "-wal"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old log is beside the database: %v", err)
	}
}

// Without a SQLite file nothing else shows that there is a server.
func TestRestoreBesidePostgresNeedsReplace(t *testing.T) {
	data := packed(t, `{"format":1,"schema":1,"kek":"`+markOf(t, kekA)+`"}`, [2]string{"files/releases/a", "old"})
	cfg := &config.Options{DataDir: t.TempDir(), CAKEK: kekA, DatabaseURL: "postgres://db/x"}
	write(t, filepath.Join(cfg.DataDir, "releases/a"), "new")
	if err := restore(cfg, false, data); err == nil || !strings.Contains(err.Error(), "--replace") {
		t.Errorf("%v", err)
	}
	equal(t, files(t, cfg.DataDir), map[string]string{"releases/a": "new"})
	if err := restore(cfg, true, data); err != nil {
		t.Fatal(err)
	}
	equal(t, files(t, cfg.DataDir), map[string]string{"releases/a": "old", "aside/releases/a": "new"})
}

func TestBackupWhileTheServerWrites(t *testing.T) {
	src := newServer(t, kekA, nil)
	db, err := storage.Open(src.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx, stop := context.WithCancel(context.Background())
	written := make(chan int)
	go func() {
		n := 0
		for ; ctx.Err() == nil; n++ {
			if err := db.SetState(context.Background(), "n", n); err != nil {
				t.Error(err)
				break
			}
		}
		written <- n
	}()
	data := create(t, src, backup.CreateOptions{Password: password})
	stop()
	if <-written == 0 {
		t.Error("nothing was written meanwhile")
	}
	dst := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	if err := restore(dst, false, data); err != nil {
		t.Fatal(err)
	}
	if got := state(t, dst); got != "from a" {
		t.Errorf("the database is %q", got)
	}
	if err := restore(src, true, data); err == nil || !strings.Contains(err.Error(), "the server is running") {
		t.Errorf("restore under a running server: %v", err)
	}
}

// A recording that is packed while the backup is made is in it.
func TestBackupWhileARecordingIsPacked(t *testing.T) {
	first := strings.Repeat("a", 4321)
	src := newServer(t, kekA, map[string]string{
		"recordings/a.cast": first, "recordings/b.cast": "b", "recordings/c.cast": "c", "recordings/c.cast.zst": "packed c",
	})
	dir := filepath.Join(src.DataDir, "recordings")
	var changed error
	data := create(t, src, backup.CreateOptions{Password: password, Recordings: true, Progress: func(n int64) {
		if n == int64(len(first)) { // the names in the folder are read
			changed = errors.Join(os.Rename(filepath.Join(dir, "b.cast"), filepath.Join(dir, "b.cast.zst")), os.Remove(filepath.Join(dir, "c.cast")))
		}
	}})
	if changed != nil {
		t.Fatal(changed)
	}
	dst := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	if err := restore(dst, false, data); err != nil {
		t.Fatal(err)
	}
	equal(t, files(t, dst.DataDir), map[string]string{
		"recordings/a.cast": first, "recordings/b.cast.zst": "b", "recordings/c.cast.zst": "packed c",
	})
}

// With systemd's DynamicUser the data directory is a link.
func TestBackupOfALinkedDataDirectory(t *testing.T) {
	src := newServer(t, kekA, map[string]string{"plugin-artifacts/p.wasm": "wasm"})
	link := filepath.Join(t.TempDir(), "platypus")
	if err := os.Symlink(src.DataDir, link); err != nil {
		t.Skip(err)
	}
	src.DataDir = link
	dst := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
	if err := restore(dst, false, create(t, src, backup.CreateOptions{Password: password})); err != nil {
		t.Fatal(err)
	}
	equal(t, files(t, dst.DataDir), map[string]string{"plugin-artifacts/p.wasm": "wasm"})
}

func TestCreateRefusesTheKeyOfAnotherServer(t *testing.T) {
	cfg := newServer(t, kekA, nil)
	db, err := storage.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(cryptobox.EnvVar, kekA)
	if _, err := linkkey.New(db).Rotate(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	create(t, cfg, backup.CreateOptions{})
	cfg.CAKEK = kekB
	if _, err := backup.Create(context.Background(), cfg, backup.CreateOptions{}, io.Discard); err == nil || !strings.Contains(err.Error(), "does not open") {
		t.Errorf("another key: %v", err)
	}
}

func TestRestoreRefuses(t *testing.T) {
	withKeys := create(t, newServer(t, kekA, nil), backup.CreateOptions{Password: password})
	withoutKeys := create(t, newServer(t, kekA, nil), backup.CreateOptions{})
	newer := newServer(t, kekA, nil)
	db, err := storage.Open(newer.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (999999, 0)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	generates := &config.Options{DataDir: "", CAKEK: kekB, CAKEKGenerate: true, CAKEKFile: "x"}
	for name, c := range map[string]struct {
		cfg  *config.Options
		used bool
		data []byte
		want string
	}{
		"a used server":        {&config.Options{CAKEK: kekA}, true, withKeys, "there is a database already"},
		"a newer backup":       {&config.Options{CAKEK: kekA}, false, create(t, newer, backup.CreateOptions{}), "newer than this server"},
		"another key":          {&config.Options{CAKEK: kekB}, false, withKeys, "--print-kek"},
		"another key, its own": {generates, false, withKeys, "--print-kek"},
		"no key in the backup": {&config.Options{CAKEK: kekB}, false, withoutKeys, "made without keys"},
		"PostgreSQL here":      {&config.Options{CAKEK: kekA, DatabaseURL: "postgres://db/x"}, false, withKeys, "this server uses PostgreSQL"},
		"some other file":      {&config.Options{CAKEK: kekA}, false, []byte("PK\x03\x04"), "not a backup"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := *c.cfg
			cfg.DataDir = t.TempDir()
			if c.used {
				write(t, cfg.DBPath(), "")
			}
			before := files(t, cfg.DataDir)
			if err := restore(&cfg, false, c.data); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v, want %q", err, c.want)
			}
			equal(t, files(t, cfg.DataDir), before)
		})
	}
}

// A backup that broke off anywhere, or was changed, is refused and leaves
// nothing behind, encrypted or not.
func TestRestoreRefusesADamagedBackup(t *testing.T) {
	src := newServer(t, kekA, map[string]string{"releases/a": strings.Repeat("some text ", 20_000)})
	for name, opts := range map[string]backup.CreateOptions{"encrypted": {Password: password}, "plain": {}} {
		t.Run(name, func(t *testing.T) {
			whole := create(t, src, opts)
			damaged := [][]byte{whole[:len(whole)-1], whole[:len(whole)-9], whole[:len(whole)-40], whole[:len(whole)/2], whole[:300]}
			flipped := slices.Clone(whole)
			// In the checksum at the end: some bits in the middle can change and
			// still unpack to the same files.
			flipped[len(flipped)-6] ^= 1
			for i, data := range append(damaged, flipped) {
				cfg := &config.Options{DataDir: t.TempDir(), CAKEK: kekA}
				if err := restore(cfg, false, data); err == nil {
					t.Errorf("%d: restored from %d of %d bytes", i, len(data), len(whole))
				}
				if left, _ := os.ReadDir(cfg.DataDir); len(left) != 0 {
					t.Errorf("%d: left %v", i, left)
				}
			}
		})
	}
}

func TestRestoreRefusesForeignNames(t *testing.T) {
	about := `{"format":1,"schema":1,"database":true,"kek":""}`
	for _, name := range []string{"files/../../x", "/etc/x", "other", "files//x"} {
		var out bytes.Buffer
		zw := gzip.NewWriter(&out)
		tw := tar.NewWriter(zw)
		for _, e := range [][2]string{{"backup.json", about}, {name, "x"}} {
			_ = tw.WriteHeader(&tar.Header{Name: e[0], Size: int64(len(e[1])), Mode: 0o600})
			_, _ = io.WriteString(tw, e[1])
		}
		_ = errors.Join(tw.Close(), zw.Close())
		cfg := &config.Options{DataDir: t.TempDir()}
		if err := restore(cfg, false, out.Bytes()); err == nil || !strings.Contains(err.Error(), "unexpected entry") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A server that has its key elsewhere never gets it beside the database, not
// even while the restore runs.
func TestUnpackLeavesTheKEKOut(t *testing.T) {
	data := create(t, newServer(t, kekA, nil), backup.CreateOptions{Password: password})
	for _, with := range []bool{true, false} {
		dir := t.TempDir()
		if err := backup.Unpack(bytes.NewReader(data), ask, dir, with); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "keys", "ca.kek")); (err == nil) != with {
			t.Errorf("with the KEK %v: %v", with, err)
		}
	}
}

func TestAPasswordLeavesNoMemoryBehind(t *testing.T) {
	src := newServer(t, kekA, nil)
	defer func(before int) { backup.WorkFactor = before }(backup.WorkFactor)
	backup.WorkFactor = 14 // 16 MB
	data := create(t, src, backup.CreateOptions{Password: password})
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if _, err := backup.KEK(bytes.NewReader(data), ask); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if after.HeapAlloc > before.HeapAlloc+8<<20 {
		t.Errorf("%d MB are left", (after.HeapAlloc-before.HeapAlloc)>>20)
	}
}

func TestPasswordAndKEK(t *testing.T) {
	data := create(t, newServer(t, kekA, nil), backup.CreateOptions{Password: password})
	if kek, err := backup.KEK(bytes.NewReader(data), ask); err != nil || kek != kekA {
		t.Errorf("KEK: %q, %v", kek, err)
	}
	wrong := func() (string, error) { return "wrong", nil }
	if _, err := backup.KEK(bytes.NewReader(data), wrong); !errors.Is(err, backup.ErrPassword) {
		t.Errorf("wrong password: %v", err)
	}
}

func TestCreateRefuses(t *testing.T) {
	pg := &config.Options{DataDir: t.TempDir(), CAKEK: kekA, DatabaseURL: "postgres://db/x"}
	if _, err := backup.Create(context.Background(), pg, backup.CreateOptions{}, io.Discard); !errors.Is(err, backup.ErrPostgres) {
		t.Errorf("PostgreSQL: %v", err)
	}
	noKey := newServer(t, kekA, nil)
	noKey.CAKEK = ""
	if _, err := backup.Create(context.Background(), noKey, backup.CreateOptions{Password: password}, io.Discard); err == nil {
		t.Error("made a backup without knowing the key")
	}
	ended, stop := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer stop()
	cfg := newServer(t, kekA, nil)
	if _, err := backup.Create(ended, cfg, backup.CreateOptions{}, io.Discard); err == nil {
		t.Error("did not stop")
	}
	if left := files(t, cfg.DataDir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
