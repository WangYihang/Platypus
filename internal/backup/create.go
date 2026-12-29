package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// CreateOptions says what goes into a backup.
type CreateOptions struct {
	// Password encrypts the backup. Without one it has no keys either.
	Password   string
	Recordings bool
	// WithoutDatabase is needed with PostgreSQL.
	WithoutDatabase bool
	// WorkDir is where the copy of the database lies meanwhile, "" for a new
	// folder beside the database.
	WorkDir string
	// Progress, if set, is called with the bytes that were read and packed.
	Progress func(bytes int64)
}

// ErrPostgres means that the caller has to accept a backup without the
// database.
var ErrPostgres = errors.New("the database is PostgreSQL: back it up with pg_dump first, then run this again with --without-database for the rest")

// Create writes a backup of the server that cfg describes to w. It returns
// what it wrote. After an error, what w got is not a backup.
func Create(ctx context.Context, cfg *config.Options, opts CreateOptions, w io.Writer) (*Manifest, error) {
	l := layoutOf(cfg)
	if err := checkCreate(cfg, l, opts); err != nil {
		return nil, err
	}
	db, err := storage.OpenExisting(cfg.DatabaseDSN())
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if err := checkKeyOpens(ctx, db, cfg.CAKEK); err != nil {
		return nil, err
	}
	m, err := describe(ctx, cfg, db, opts)
	if err != nil {
		return nil, err
	}
	copied, cleanUp, err := copyDatabase(ctx, l, db, opts.WorkDir)
	if err != nil {
		return nil, err
	}
	defer cleanUp()

	w = &stopWriter{ctx, w}
	out := w
	closers := []io.Closer{}
	if opts.Password != "" {
		sealed, err := seal(w, opts.Password)
		if err != nil {
			return nil, err
		}
		out, closers = sealed, append(closers, sealed)
	}
	// Level 1: the others take several times as long for a few percent.
	zw, err := gzip.NewWriterLevel(out, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	pw := &packer{tw: tar.NewWriter(zw), at: m.At, progress: opts.Progress}
	closers = append(closers, zw, pw.tw)
	if err := pw.fill(l, cfg.CAKEK, m, copied); err != nil {
		return nil, err
	}
	m.Parts = pw.parts
	for _, c := range slices.Backward(closers) {
		if err := c.Close(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func checkCreate(cfg *config.Options, l layout, opts CreateOptions) error {
	if opts.Password != "" {
		if err := CheckNewPassword(opts.Password); err != nil {
			return err
		}
	}
	switch {
	case l.database == "" && !opts.WithoutDatabase:
		return ErrPostgres
	case l.database != "" && opts.WithoutDatabase:
		return errors.New("--without-database is for PostgreSQL; this server has SQLite")
	case cfg.CAKEK == "":
		return fmt.Errorf("there is no key at %s: name the server's own with --ca-kek-file, as without it the backup is worthless", l.kekFile)
	}
	return nil
}

// checkKeyOpens refuses a key that is not the one of this database: that
// would only be found when the backup is needed.
func checkKeyOpens(ctx context.Context, db *storage.DB, kek string) error {
	keys, err := db.ServerLinkKeys().List(ctx)
	if err != nil {
		return fmt.Errorf("read the link key: %w", err)
	}
	if len(keys) == 0 { // the server never ran
		return nil
	}
	if _, err := cryptobox.OpenWith(kek, keys[0].PrivKeyNonce, keys[0].PrivKeyCT); err != nil {
		return errors.New("the key given here does not open this database, so the backup would be worthless: name the server's own with --ca-kek-file")
	}
	return nil
}

func describe(ctx context.Context, cfg *config.Options, db *storage.DB, opts CreateOptions) (*Manifest, error) {
	schema, err := db.SchemaVersion(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the version of the database: %w", err)
	}
	edition, editionSchema, err := db.Edition(ctx)
	if err != nil {
		return nil, err
	}
	mark, err := cryptobox.Mark(cfg.CAKEK)
	if err != nil {
		return nil, err
	}
	format := formatOpen
	if edition != "" {
		format = formatEdition
	}
	m := &Manifest{
		Format: format, Version: version.Version, Schema: schema, Edition: edition, EditionSchema: editionSchema, At: time.Now().UTC().Truncate(time.Second),
		Database: !opts.WithoutDatabase, Keys: opts.Password != "", KEK: mark, LeftOut: leftOut(opts),
	}
	if cfg.ObjectsBackend == objstore.BackendS3 {
		m.Bucket = cfg.ObjectsS3Bucket
	}
	return m, nil
}

func leftOut(opts CreateOptions) []string {
	out := slices.Clone(neverIn)
	if !opts.Recordings {
		out = append(out, "recordings")
	}
	if opts.Password == "" {
		out = append(out, keyFiles...)
	}
	return out
}

// copyDatabase copies the database next to itself, or into workDir: it can be
// larger than /tmp, which in the container is in memory.
func copyDatabase(ctx context.Context, l layout, db *storage.DB, workDir string) (path string, cleanUp func(), err error) {
	if l.database == "" {
		return "", func() {}, nil
	}
	if workDir == "" {
		if err := EnoughSpace(l.database, 1); err != nil {
			return "", nil, err
		}
		removeOldWork(filepath.Dir(l.database))
		workDir = filepath.Dir(l.database)
	}
	dir, err := os.MkdirTemp(workDir, workPrefix)
	if err != nil {
		return "", nil, err
	}
	cleanUp = func() { _ = os.RemoveAll(dir) }
	path = filepath.Join(dir, databaseName)
	if err := db.CopySQLiteFile(ctx, path); err != nil {
		cleanUp()
		return "", nil, fmt.Errorf("copy the database: %w", err)
	}
	return path, cleanUp, nil
}

// removeOldWork deletes what a killed command left more than a day ago.
func removeOldWork(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, workPrefix+"*"))
	for _, path := range old {
		if st, err := os.Lstat(path); err == nil && st.IsDir() && time.Since(st.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(path)
		}
	}
}

// packer writes the entries and notes their checksums.
type packer struct {
	tw   *tar.Writer
	at   time.Time
	sums strings.Builder
	// parts are in the order of the tar, so only the last one grows.
	parts []Part

	progress func(bytes int64)

	last string // the name of the last entry
}

func (p *packer) count(name string, size int64) {
	part, _, _ := strings.Cut(strings.TrimPrefix(name, filesPrefix), "/")
	if part == manifestName || part == sumsName {
		return
	}
	if n := len(p.parts); n == 0 || p.parts[n-1].Name != part {
		p.parts = append(p.parts, Part{Name: part})
	}
	last := &p.parts[len(p.parts)-1]
	last.Files++
	last.Bytes += size
}

func (p *packer) fill(l layout, kek string, m *Manifest, database string) error {
	about, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := p.bytes(manifestName, append(about, '\n')); err != nil {
		return err
	}
	if database != "" {
		if err := p.file(databaseName, database); err != nil {
			return err
		}
	}
	if m.Keys {
		if err := p.keys(l, kek); err != nil {
			return err
		}
	}
	if err := l.walk(m.LeftOut, p.file); err != nil {
		return err
	}
	return p.bytes(sumsName, []byte(p.sums.String()))
}

func (p *packer) keys(l layout, kek string) error {
	if err := p.bytes(keysPrefix+kekName, []byte(kek+"\n")); err != nil {
		return err
	}
	for _, name := range keyFiles {
		if err := p.file(keysPrefix+name, filepath.Join(l.dataDir, name)); err != nil {
			return err
		}
	}
	return nil
}

// keepsOut reports whether rel, a path in the data directory, is not among the
// files of a backup.
func (l layout) keepsOut(rel string, leftOut []string) bool {
	if slices.Contains(leftOut, filepath.ToSlash(rel)) {
		return true
	}
	top := !strings.ContainsRune(rel, filepath.Separator)
	return top && (l.own(rel) || slices.Contains(keyFiles, rel))
}

// walk calls add with each file of the data directory that is in a backup, and
// its name there.
func (l layout) walk(leftOut []string, add func(name, path string) error) error {
	// WalkDir does not follow a link, and with systemd's DynamicUser the data
	// directory is one.
	root, err := filepath.EvalSymlinks(l.dataDir)
	if err != nil {
		return err
	}
	database := l.databaseFiles()
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil || rel == "." {
			return errors.Join(err, relErr)
		}
		if l.keepsOut(rel, leftOut) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil // deleted by the server meanwhile
		}
		if err != nil || d.IsDir() || isOneOf(path, database) {
			return err
		}
		return add(filesPrefix+filepath.ToSlash(rel), path)
	})
}

// file adds a file, or what a link to a file points to. One that is gone is
// left out: the server deletes files while this runs.
func (p *packer) file(name, path string) error {
	if name == p.last {
		return nil
	}
	// Before it is opened: opening a named pipe would wait for ever.
	if st, err := os.Stat(path); err == nil && !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file, or a link to a folder; move it out of the data directory", path)
	}
	f, err := os.Open(path) //nolint:gosec // G304: in the data directory
	if errors.Is(err, fs.ErrNotExist) {
		if !strings.HasSuffix(name, ".cast") {
			return nil
		}
		// A recording that was packed meanwhile. If the packed file was there
		// already, it comes next once more.
		return p.file(name+".zst", path+".zst")
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	// A log file may grow meanwhile; its size at the start counts.
	if err := p.entry(name, st.Size(), st.ModTime(), io.LimitReader(f, st.Size())); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func (p *packer) bytes(name string, data []byte) error {
	return p.entry(name, int64(len(data)), p.at, bytes.NewReader(data))
}

func (p *packer) entry(name string, size int64, at time.Time, r io.Reader) error {
	if strings.ContainsAny(name, "\n\\") {
		return errors.New("a name with a line break or a backslash cannot be in a backup")
	}
	if err := p.tw.WriteHeader(&tar.Header{Name: name, Size: size, Mode: 0o600, ModTime: at.Truncate(time.Second)}); err != nil {
		return err
	}
	sum := sha256.New()
	to := []io.Writer{p.tw, sum}
	if p.progress != nil {
		to = append(to, progressWriter(p.progress))
	}
	n, err := io.Copy(io.MultiWriter(to...), r)
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("the file became shorter while it was read; try again")
	}
	fmt.Fprintf(&p.sums, "%s  %s\n", hex.EncodeToString(sum.Sum(nil)), name)
	p.count(name, size)
	p.last = name
	return nil
}

// stopWriter ends a long write when ctx ends.
type stopWriter struct {
	ctx context.Context
	w   io.Writer
}

func (s *stopWriter) Write(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.w.Write(p)
}

type progressWriter func(bytes int64)

func (f progressWriter) Write(p []byte) (int, error) {
	f(int64(len(p)))
	return len(p), nil
}

// contentSize is how many bytes Create packs for opts, without the database.
func (l layout) contentSize(opts CreateOptions) (n int64, err error) {
	err = l.walk(leftOut(opts), func(_, path string) error {
		st, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err == nil {
			n += st.Size()
		}
		return err
	})
	return n, err
}
