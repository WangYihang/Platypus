package backup

import (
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
	l := layoutOf(cfg)
	if err := checkServer(ctx, cfg, l, opts.Replace); err != nil {
		return nil, err
	}
	b, err := newReader(&stopReader{ctx, r}, opts.Password)
	if err != nil {
		return nil, err
	}
	writeKEK, err := checkManifest(cfg, l, b.about, opts.Replace)
	if err != nil {
		return nil, err
	}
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
	work, err := os.MkdirTemp(l.dataDir, workPrefix)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	if err := b.unpack(work); err != nil {
		return nil, err
	}
	if err := giveTo(l.dataDir, work); err != nil {
		return nil, err
	}
	mv := &mover{suffix: asidePrefix + time.Now().UTC().Format("20060102-150405")}
	if err := mv.swap(l, b.about, old, work, writeKEK); err != nil {
		return nil, errors.Join(err, mv.undo())
	}
	for _, dir := range mv.aside {
		_ = giveTo(l.dataDir, dir) // the restore is complete without it
	}
	return &Restored{Manifest: b.about, Aside: mv.aside}, nil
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
			raw, err := b.small()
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
	switch {
	case m.Format > format || m.Schema > known:
		return false, fmt.Errorf("the backup is of %s, which is newer than this server (%s): use that version", m.Version, version.Version)
	case m.Database && l.database == "":
		return false, errors.New("the backup has a SQLite database, and this server uses PostgreSQL: restore it without --database-url, then see docs/database.md")
	case !m.Database && l.database != "":
		return false, errors.New("the backup is of a server with PostgreSQL: set --database-url, and restore the database with pg_restore")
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
	own := (cfg.Dev || cfg.CAKEKGenerate) && l.kekFile != ""
	switch {
	case mark == m.KEK:
		return false, nil
	case !m.Keys:
		return false, errors.New("the key of this server is not the one the backup needs, and the backup was made without keys")
	case own && (mark == "" || replace):
		return true, nil
	}
	return false, errors.New("the key of this server is not the one the backup needs: get that with `platypus-server restore --print-kek`, put it where this server has its key (secrets/ca.kek with Compose, /etc/platypus/ca.kek with systemd), and run this again")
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
		err = v.into(filepath.Join(work, filepath.FromSlash(filesPrefix)), l.dataDir)
	}
	if err == nil {
		err = v.keys(l, filepath.Join(work, filepath.FromSlash(keysPrefix)), writeKEK)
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
	kek := filepath.Join(from, kekName)
	if writeKEK {
		if err := v.replaceKEK(kek, l.kekFile); err != nil {
			return err
		}
	}
	if err := os.Remove(kek); err != nil && !os.IsNotExist(err) {
		return err
	}
	return v.into(from, l.dataDir)
}

func (v *mover) into(from, dir string) error {
	entries, err := os.ReadDir(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := v.move(filepath.Join(from, e.Name()), filepath.Join(dir, e.Name())); err != nil {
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
