package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// passwordFlags is where backup and restore take the password from; without
// either they ask on the terminal.
type passwordFlags struct {
	Password     string `name:"password" env:"PLATYPUS_BACKUP_PASSWORD" hidden:""`
	PasswordFile string `name:"password-file" env:"PLATYPUS_BACKUP_PASSWORD_FILE" placeholder:"PATH" help:"Read the password from this file. Or set PLATYPUS_BACKUP_PASSWORD; without either the command asks for it."`
}

type backupCmd struct {
	passwordFlags
	Output          string `name:"output" short:"o" placeholder:"PATH" help:"Write to this file, only readable by you, instead of standard output."`
	Recordings      bool   `name:"recordings" help:"Include the terminal recordings."`
	NoEncryption    bool   `name:"no-encryption" help:"Without a password, and without the keys: only for a backup that stays on this server, which still has them."`
	WithoutDatabase bool   `name:"without-database" help:"With PostgreSQL: everything but the database, which pg_dump backs up."`
}

type restoreCmd struct {
	passwordFlags
	File     string `arg:"" optional:"" placeholder:"FILE" help:"The backup; standard input without it."`
	Replace  bool   `name:"replace" help:"Also when the server has data already, which is moved into a folder before-restore-<time>."`
	PrintKEK bool   `name:"print-kek" help:"Only print the key-encryption-key that is in the backup, and change nothing."`
}

const passwordWarning = "Keep the password in a safe place, apart from the backup. Without it the backup is worthless: nobody can recover it."

func runBackup(cfg *config.Options, cmd backupCmd) int {
	ctx, stop := interruptible()
	defer stop()
	if err := makeBackup(ctx, cfg, cmd, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server backup:", err)
		return 1
	}
	return 0
}

// interruptible ends with Ctrl+C, and when the reader of standard output goes
// away, so that the copy of the database is deleted.
func interruptible() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGPIPE)
}

func makeBackup(ctx context.Context, cfg *config.Options, cmd backupCmd, stdout, say io.Writer) error {
	opts := backup.CreateOptions{Recordings: cmd.Recordings, WithoutDatabase: cmd.WithoutDatabase}
	if cmd.Output == "" && isTerminal(stdout) {
		return errors.New("name a file with -o, or send the output to one with >")
	}
	if cmd.Output != "" && inside(cfg.DataDir, cmd.Output) {
		return errors.New("the output is in the data directory: it would be lost with it, and be part of the next backup")
	}
	if !cmd.NoEncryption {
		fmt.Fprintln(say, passwordWarning)
		var err error
		if opts.Password, err = cmd.password(ctx, say, true); err != nil {
			return err
		}
	}
	started := time.Now()
	size := &counter{w: stdout}
	var m *backup.Manifest
	write := func(w io.Writer) (err error) {
		size.w = w
		m, err = backup.Create(ctx, cfg, opts, size)
		return err
	}
	var err error
	if cmd.Output == "" {
		err = write(stdout)
	} else {
		err = writeWhole(cmd.Output, write)
	}
	if err != nil {
		return err
	}
	describeBackup(say, m)
	fmt.Fprintf(say, "In it        %s\n", contents(m))
	fmt.Fprintf(say, "Size         %.1f MB, in %.0f s\n", float64(size.n)/(1<<20), time.Since(started).Seconds())
	if cmd.NoEncryption {
		fmt.Fprintln(say, "Not encrypted, and without the keys: it can only be restored on this server.")
		return nil
	}
	fmt.Fprintln(say, passwordWarning)
	rememberBackup(ctx, cfg, m, size.n, say)
	return nil
}

// contents is what the backup has, so that an empty one is noticed.
func contents(m *backup.Manifest) string {
	parts := []string{}
	if m.Database {
		parts = append(parts, fmt.Sprintf("the database with %d hosts", m.Hosts))
	}
	if m.Keys {
		parts = append(parts, "the keys")
	}
	for _, name := range slices.Sorted(maps.Keys(m.Files)) {
		parts = append(parts, fmt.Sprintf("%s (%d files)", name, m.Files[name]))
	}
	return strings.Join(parts, ", ")
}

func describeBackup(say io.Writer, m *backup.Manifest) {
	fmt.Fprintf(say, "Version      %s, database schema %d\nMade         %s\n", m.Version, m.Schema, m.At.Format(time.RFC3339))
	fmt.Fprintf(say, "Not in it    %s\n", strings.Join(m.LeftOut, ", "))
	if !m.Database {
		fmt.Fprintln(say, "Not in it    the PostgreSQL database: keep the file of pg_dump with this one")
	}
	if m.Bucket != "" {
		fmt.Fprintf(say, "Not in it    the objects in the bucket %s\n", m.Bucket)
	}
}

// rememberBackup stores the time, for the warning in the web UI. A failure
// does not make the backup a bad one.
func rememberBackup(ctx context.Context, cfg *config.Options, m *backup.Manifest, size int64, say io.Writer) {
	db, err := storage.OpenExisting(cfg.DatabaseDSN())
	if err == nil {
		err = errors.Join(db.SetState(ctx, storage.StateLastBackup, storage.LastBackup{At: m.At, Version: m.Version, Bytes: size}), db.Close())
	}
	if err != nil {
		fmt.Fprintln(say, "The backup is complete, but the server could not be told of it:", err)
	}
}

func runRestore(cfg *config.Options, cmd restoreCmd) int {
	ctx, stop := interruptible()
	defer stop()
	if err := restoreBackup(ctx, cfg, cmd, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-server restore:", err)
		return 1
	}
	return 0
}

func restoreBackup(ctx context.Context, cfg *config.Options, cmd restoreCmd, stdin io.Reader, stdout, say io.Writer) error {
	in := stdin
	if cmd.File != "" {
		f, err := os.Open(cmd.File)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	password := func() (string, error) { return cmd.password(ctx, say, false) }
	if cmd.PrintKEK {
		kek, err := backup.KEK(in, password)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, kek)
		return err
	}
	done, err := backup.Restore(ctx, cfg, backup.RestoreOptions{Password: password, Replace: cmd.Replace}, in)
	if err != nil {
		return err
	}
	describeBackup(say, &done.Manifest)
	for _, dir := range done.Aside {
		fmt.Fprintf(say, "The data that was there is now in %s. Delete it when everything works.\n", dir)
	}
	fmt.Fprintln(say, "Restored. Start the server.")
	return nil
}

// minPassword is for a new backup: whoever has the file can try passwords for
// ever.
const minPassword = 12

func checkNewPassword(pw string) error {
	if utf8.RuneCountInString(pw) < minPassword {
		return fmt.Errorf("the password needs at least %d characters", minPassword)
	}
	return nil
}

// password returns the password. The one of a new backup is checked, and asked
// twice.
func (p passwordFlags) password(ctx context.Context, say io.Writer, forNew bool) (string, error) {
	pw := p.Password
	if p.PasswordFile != "" {
		if pw != "" {
			return "", errors.New("PLATYPUS_BACKUP_PASSWORD and --password-file are both set; use one")
		}
		raw, err := os.ReadFile(p.PasswordFile)
		if err != nil {
			return "", err
		}
		pw = string(bytes.TrimRight(raw, "\r\n"))
	}
	if pw != "" {
		if forNew {
			return pw, checkNewPassword(pw)
		}
		return pw, nil
	}
	if p.PasswordFile != "" {
		return "", errors.New(p.PasswordFile + " is empty")
	}
	return askPassword(ctx, say, forNew)
}

func askPassword(ctx context.Context, say io.Writer, forNew bool) (string, error) {
	// Not standard input: that may be the backup.
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return "", errors.New("a password is needed: set PLATYPUS_BACKUP_PASSWORD or --password-file")
	}
	defer func() { _ = tty.Close() }()
	fd := int(tty.Fd()) //nolint:gosec // G115: a file descriptor
	ask := func(prompt string) (string, error) {
		// Ctrl+C ends ctx and not the read, which has the echo off.
		if state, err := term.GetState(fd); err == nil {
			defer context.AfterFunc(ctx, func() { _ = term.Restore(fd, state); os.Exit(1) })()
		}
		fmt.Fprint(say, prompt)
		raw, err := term.ReadPassword(fd)
		fmt.Fprintln(say)
		return string(raw), err
	}
	pw, err := ask("Password of the backup: ")
	if err != nil {
		return "", err
	}
	if pw == "" {
		return "", errors.New("the password is empty")
	}
	if forNew {
		if err := checkNewPassword(pw); err != nil {
			return "", err
		}
		again, err := ask("Once more: ")
		if err != nil {
			return "", err
		}
		if again != pw {
			return "", errors.New("the two passwords differ")
		}
	}
	return pw, nil
}

func inside(dir, path string) bool {
	dir, errDir := filepath.Abs(dir)
	path, errPath := filepath.Abs(path)
	rel, err := filepath.Rel(dir, path)
	return errDir == nil && errPath == nil && err == nil && filepath.IsLocal(rel)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) //nolint:gosec // G115: a file descriptor
}

// writeWhole writes path only as a whole: a backup that breaks off does not
// get the name of a good one.
func writeWhole(path string, write func(io.Writer) error) error {
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // G304: the operator's own path
	if err != nil {
		return err
	}
	if err := errors.Join(f.Chmod(0o600), write(f), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(part))
	}
	return os.Rename(part, path)
}

type counter struct {
	w io.Writer
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
