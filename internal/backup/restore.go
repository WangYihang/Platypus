package backup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// RestoreOptions says how to restore.
type RestoreOptions struct {
	// Password is asked only when the backup is encrypted.
	Password func() (string, error)
	// Replace moves the data of a used server aside.
	Replace bool
	// WorkDir is where the backup is unpacked, "" for a new folder in the data
	// directory. It must be on the disk of that.
	WorkDir string
	// Running is for a server that restores by itself: it stops before Apply,
	// and never fills its own disk.
	Running bool
}

// Restored is what a restore did.
type Restored struct {
	Manifest
	// Aside are the folders with the data that was there before.
	Aside []string
}

// Restore puts a backup in the place of the server that cfg describes, which
// must be stopped. It changes nothing there before the whole backup is
// unpacked and checked.
func Restore(ctx context.Context, cfg *config.Options, opts RestoreOptions, r io.Reader) (*Restored, error) {
	p, err := Prepare(ctx, cfg, opts, r)
	if err != nil {
		return nil, err
	}
	defer p.Discard()
	return p.Apply(ctx)
}

// Prepared is a backup that is unpacked and checked, beside the data that it
// will replace.
type Prepared struct {
	Manifest
	cfg      *config.Options
	opts     RestoreOptions
	work     string
	writeKEK bool
}

// Prepare unpacks and checks a backup. The caller ends it with Discard.
func Prepare(ctx context.Context, cfg *config.Options, opts RestoreOptions, r io.Reader) (*Prepared, error) {
	l := layoutOf(cfg)
	if !opts.Running {
		if err := checkServer(ctx, cfg, l, opts.Replace); err != nil {
			return nil, err
		}
	}
	b, err := newReader(&stopReader{ctx, r}, opts.Password)
	if err != nil {
		return nil, err
	}
	writeKEK, err := checkManifest(cfg, l, b.about, opts.Replace)
	if err != nil {
		return nil, err
	}
	b.withKEK = writeKEK
	if err := os.MkdirAll(l.dataDir, 0o700); err != nil {
		return nil, err
	}
	old, err := inTheWay(l, b.about)
	if err != nil {
		return nil, err
	}
	// With SQLite the database tells, see checkServer.
	if l.database == "" && len(old) > 0 && !opts.Replace {
		return nil, fmt.Errorf("the server has files already, such as %s: stop it, and use --replace to move them into a folder %s<time>", old[0], asidePrefix)
	}
	if opts.Running { // it cleans up when it starts, and its upload may take days
		b.room = roomIn(l.dataDir)
	} else {
		removeOldWork(l.dataDir)
	}
	work, err := os.MkdirTemp(cmp.Or(opts.WorkDir, l.dataDir), workPrefix)
	if err != nil {
		return nil, err
	}
	p := &Prepared{Manifest: b.about, cfg: cfg, opts: opts, work: work, writeKEK: writeKEK}
	err = b.unpack(work)
	if err == nil && b.about.Database {
		err = inDatabaseTime(ctx, p.endSessions)
	}
	if err := errors.Join(err, giveTo(l.dataDir, work)); err != nil {
		p.Discard()
		return nil, err
	}
	return p, nil
}

// RestoredEdition is a hook of the edition of this program: it gets the unpacked
// database of a backup of that edition, before it takes the place of the
// server's own. What it fails with refuses the restore. The tables are of the
// version that the backup is of. PostgreSQL's own tools restore without it.
var RestoredEdition func(context.Context, *storage.DB) error

// endSessions signs everybody out and ends the links to join, for a new
// password and of displays: what ended or was used since the backup would work again.
func (p *Prepared) endSessions(ctx context.Context) error {
	db, err := storage.OpenExisting(filepath.Join(p.work, databaseName))
	if err != nil {
		return err
	}
	edition, _, err := db.Edition(ctx)
	if errors.Is(err, storage.ErrOtherEdition) { // the manifest did not say it
		err = refuse(ProblemOtherEdition, "%v", err)
	}
	if err != nil {
		return errors.Join(err, db.Close())
	}
	if edition != "" && RestoredEdition != nil {
		err = RestoredEdition(ctx, db)
	}
	return errors.Join(
		err,
		db.AuthTokens().RevokeAllSessions(ctx, "restored from a backup", time.Now()),
		db.AccountLinks().DeleteAll(ctx),
		db.Displays().DeleteAll(ctx),
		db.Close(),
	)
}

// Discard deletes what was unpacked and not applied.
func (p *Prepared) Discard() { _ = os.RemoveAll(p.work) }

// Apply moves the data of the server aside and the backup into its place. If
// that fails, it takes everything back.
func (p *Prepared) Apply(ctx context.Context) (*Restored, error) {
	l := layoutOf(p.cfg)
	if p.opts.Running {
		if err := checkServer(ctx, p.cfg, l, p.opts.Replace); err != nil {
			return nil, err
		}
	}
	old, err := inTheWay(l, p.Manifest)
	if err != nil {
		return nil, err
	}
	mv := &mover{suffix: asidePrefix + time.Now().UTC().Format("20060102-150405")}
	if err := mv.swap(l, p.Manifest, old, p.work, p.writeKEK); err != nil {
		return nil, errors.Join(err, mv.undo())
	}
	for _, dir := range mv.aside {
		_ = giveTo(l.dataDir, dir) // the restore is complete without it
	}
	return &Restored{Manifest: p.Manifest, Aside: mv.aside}, nil
}

// KEK returns the key in an encrypted backup, for where the server has it: a
// container cannot write its own secret.
func KEK(r io.Reader, password func() (string, error)) (string, error) {
	b, err := newReader(r, password)
	if err != nil {
		return "", err
	}
	if !b.about.Keys {
		return "", errors.New("this backup was made without keys")
	}
	for {
		h, err := b.tr.Next()
		if err != nil {
			return "", fmt.Errorf("%w (%v)", ErrIncomplete, err)
		}
		if h.Name == keysPrefix+kekName {
			raw, err := b.small(maxKEK)
			return strings.TrimSpace(string(raw)), err
		}
	}
}

func checkServer(ctx context.Context, cfg *config.Options, l layout, replace bool) error {
	if l.database == "" || !exists(l.database) {
		return nil
	}
	if !replace {
		return fmt.Errorf("there is a database already, %s: --replace moves the data that is there into a folder %s<time>", l.database, asidePrefix)
	}
	db, err := storage.OpenExisting(cfg.DatabaseDSN())
	if err != nil {
		return err
	}
	inUse, err := db.SQLiteInUse(ctx)
	if err := errors.Join(err, db.Close()); err != nil {
		return err
	}
	if inUse {
		return errors.New("the server is running: stop it first")
	}
	return nil
}

// checkManifest refuses what this server cannot use. writeKEK is true when the
// key of the backup has to be written to where the server makes its own.
func checkManifest(cfg *config.Options, l layout, m Manifest, replace bool) (writeKEK bool, err error) {
	known, err := storage.ExpectedSchemaVersion()
	if err != nil {
		return false, err
	}
	edition, editionSchema, err := storage.ExpectedEdition()
	if err != nil {
		return false, err
	}
	switch {
	case m.Edition != "" && m.Edition != edition:
		return false, refuse(ProblemOtherEdition, "the backup is of another edition of Platypus (%s): restore it with the program of that edition", m.Edition)
	case m.Format > formatEdition || m.Schema > known || m.EditionSchema > editionSchema:
		return false, refuse(ProblemNewer, "the backup is of %s, which is newer than this server (%s): use that version", m.Version, version.Version)
	case m.Database && l.database == "":
		return false, refuse(ProblemPostgres, "the backup has a SQLite database, and this server uses PostgreSQL: restore it without --database-url, then see docs/database.md")
	case !m.Database && l.database != "":
		return false, refuse(ProblemPostgres, "the backup is of a server with PostgreSQL: set --database-url, and restore the database with pg_restore")
	}
	return checkKEK(cfg, l, m, replace)
}

func checkKEK(cfg *config.Options, l layout, m Manifest, replace bool) (write bool, err error) {
	mark := ""
	if cfg.CAKEK != "" {
		if mark, err = cryptobox.Mark(cfg.CAKEK); err != nil {
			return false, err
		}
	}
	own := (cfg.Dev || cfg.CAKEKGenerate) && l.kekFile != "" && (mark == "" || hasKEK(l.kekFile, cfg.CAKEK))
	switch {
	case mark == m.KEK:
		return false, nil
	case !m.Keys:
		return false, refuse(ProblemNoKeys, "the key of this server is not the one the backup needs, and the backup was made without keys")
	case own && (mark == "" || replace):
		return true, nil
	}
	return false, refuse(ProblemOtherKey, "the key of this server is not the one the backup needs: get that with `platypus-server restore --print-kek`, put it where this server has its key (secrets/ca.kek with Compose, /etc/platypus/ca.kek with systemd), and run this again")
}

// hasKEK reports whether the server has its key from this file, and not from
// its environment, where a restore cannot replace it.
func hasKEK(file, kek string) bool {
	raw, err := os.ReadFile(file) //nolint:gosec // G304: of the configuration
	return err == nil && strings.TrimSpace(string(raw)) == kek
}

// mover renames, and can take it back.
type mover struct {
	suffix string
	aside  []string
	back   []func() error
}

func (v *mover) move(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	v.back = append(v.back, func() error { return os.Rename(to, from) })
	return nil
}

// putAside moves path, if it is there, into a folder beside it.
func (v *mover) putAside(path string) error {
	if !exists(path) {
		return nil
	}
	dir := filepath.Join(filepath.Dir(path), v.suffix)
	if !slices.Contains(v.aside, dir) {
		v.aside = append(v.aside, dir)
	}
	return v.move(path, filepath.Join(dir, filepath.Base(path)))
}

func (v *mover) undo() error {
	var errs []error
	for _, back := range slices.Backward(v.back) {
		errs = append(errs, back())
	}
	for _, dir := range v.aside {
		_ = os.Remove(dir) // stays unless it is empty
	}
	return errors.Join(errs...)
}

// swap moves what the server has aside and what is in work into its place.
func (v *mover) swap(l layout, m Manifest, old []string, work string, writeKEK bool) error {
	var err error
	for _, path := range old {
		if err = v.putAside(path); err != nil {
			break
		}
	}
	if err == nil {
		err = v.into(filepath.Join(work, filepath.FromSlash(filesPrefix)), l)
	}
	if err == nil {
		err = v.keys(l, filepath.Join(work, filepath.FromSlash(keysPrefix)), writeKEK)
	}
	if wal := l.database + "-wal"; err == nil && m.Database && exists(wal) {
		err = fmt.Errorf("%s is in the way", wal) // SQLite would add it to the database
	}
	if err == nil && m.Database {
		err = v.place(filepath.Join(work, databaseName), l.database)
	}
	return err
}

// inTheWay is the data of the server that a restore moves aside. Whatever the
// backup leaves out stays as it is.
func inTheWay(l layout, m Manifest) ([]string, error) {
	entries, err := os.ReadDir(l.dataDir)
	if err != nil {
		return nil, err
	}
	var old []string
	for _, e := range entries {
		if !l.own(e.Name()) && !slices.Contains(m.LeftOut, e.Name()) {
			old = append(old, filepath.Join(l.dataDir, e.Name()))
		}
	}
	if m.Database {
		old = append(old, l.database, l.database+"-wal", l.database+"-shm")
	}
	return old, nil
}

func (v *mover) keys(l layout, from string, writeKEK bool) error {
	if writeKEK {
		if err := v.replaceKEK(filepath.Join(from, kekName), l.kekFile); err != nil {
			return err
		}
	}
	return v.into(from, l)
}

// into moves what is in from into the data directory. It leaves out what has a
// place of its own, such as the database that was checked, and replaces nothing.
func (v *mover) into(from string, l layout) error {
	entries, err := os.ReadDir(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if l.own(e.Name()) {
			continue
		}
		to := filepath.Join(l.dataDir, e.Name())
		if exists(to) {
			return fmt.Errorf("%s is in the way", to)
		}
		if err := v.move(filepath.Join(from, e.Name()), to); err != nil {
			return err
		}
	}
	return nil
}

func (v *mover) replaceKEK(from, to string) error {
	if err := v.putAside(to); err != nil {
		return err
	}
	return v.place(from, to)
}

// place moves a file, also to another disk: the key and the database may have
// one of their own.
func (v *mover) place(from, to string) error {
	if err := v.move(from, to); err == nil {
		return nil
	}
	in, err := os.Open(from) //nolint:gosec // G304: our own copy
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: of the configuration
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Sync(), out.Close(), giveTo(filepath.Dir(to), to)); err != nil {
		return errors.Join(err, os.Remove(to))
	}
	v.back = append(v.back, func() error { return os.Remove(to) })
	return nil
}

// stopReader ends a long read when ctx ends.
type stopReader struct {
	ctx context.Context
	r   io.Reader
}

func (s *stopReader) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.r.Read(p)
}
