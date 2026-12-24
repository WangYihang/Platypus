package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// reader reads a backup from its start to its end, once.
type reader struct {
	plain io.Reader // what age gives, or the file itself
	zr    *gzip.Reader
	tr    *tar.Reader
	about Manifest
	sums  strings.Builder
	// withKEK writes the KEK too. Without need it does not touch the disk: a
	// killed restore would leave it beside the database.
	withKEK bool
	// room is how many bytes unpack may write, 0 for no limit.
	room int64
}

// The largest backup.json and KEK that are read into memory.
const (
	maxManifest = 1 << 20
	maxKEK      = 1 << 10
)

// newReader reads up to and with backup.json.
func newReader(r io.Reader, password func() (string, error)) (*reader, error) {
	plain, err := open(r, password)
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(plain)
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrIncomplete, err)
	}
	b := &reader{plain: plain, zr: zr, tr: tar.NewReader(zr)}
	h, err := b.tr.Next()
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrIncomplete, err)
	}
	if h.Name != manifestName {
		return nil, refuse(ProblemNotABackup, "this is not a backup of platypus-server: it does not start with "+manifestName)
	}
	raw, err := b.small(maxManifest)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &b.about); err != nil {
		return nil, fmt.Errorf("%s: %w", manifestName, err)
	}
	b.note(sha256.Sum256(raw), manifestName)
	return b, nil
}

func (b *reader) small(limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(b.tr, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrIncomplete, err)
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%w (an entry is too large)", ErrDamaged)
	}
	return raw, nil
}

func (b *reader) note(sum [sha256.Size]byte, name string) {
	fmt.Fprintf(&b.sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
}

// unpack writes every entry under dir, and compares all checksums at the end.
func (b *reader) unpack(dir string) error {
	for {
		h, err := b.tr.Next()
		if err != nil { // the end of the tar too: SHA256SUMS comes before it
			return fmt.Errorf("%w (%v)", ErrIncomplete, err)
		}
		if h.Name == sumsName {
			return b.finish()
		}
		if h.Name == keysPrefix+kekName && !b.withKEK {
			raw, err := b.small(maxKEK)
			if err != nil {
				return err
			}
			b.note(sha256.Sum256(raw), h.Name)
			continue
		}
		if err := b.write(dir, h); err != nil {
			return err
		}
	}
}

func (b *reader) finish() error {
	want, err := b.small(int64(b.sums.Len()))
	if err != nil {
		return err
	}
	if string(want) != b.sums.String() {
		return ErrDamaged
	}
	// The ends of tar, gzip and age are only checked when they are read.
	if _, err := b.tr.Next(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w (something follows %s: %v)", ErrIncomplete, sumsName, err)
	}
	for _, r := range []io.Reader{b.zr, b.plain} {
		if _, err := io.Copy(io.Discard, r); err != nil {
			return fmt.Errorf("%w (%v)", ErrIncomplete, err)
		}
	}
	return nil
}

func (b *reader) write(dir string, h *tar.Header) error {
	known := h.Name == databaseName || strings.HasPrefix(h.Name, filesPrefix) || strings.HasPrefix(h.Name, keysPrefix)
	if h.Typeflag != tar.TypeReg || !known || path.Clean(h.Name) != h.Name || !filepath.IsLocal(filepath.FromSlash(h.Name)) {
		return fmt.Errorf("%w (unexpected entry %q)", ErrDamaged, h.Name)
	}
	if b.room > 0 {
		// Also an empty file takes room.
		if b.room -= h.Size + 4<<10; b.room <= 0 {
			return &NoSpaceError{Dir: dir, Need: uint64(h.Size)} //nolint:gosec // G115: tar has no negative size
		}
	}
	dst := filepath.Join(dir, filepath.FromSlash(h.Name))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: under dir, see IsLocal
	if err != nil {
		return err
	}
	sum := sha256.New()
	in := &readErr{r: b.tr}
	_, err = io.Copy(io.MultiWriter(f, sum), in)
	if in.err != nil {
		err = fmt.Errorf("%w (%v)", ErrIncomplete, in.err)
	}
	// Synced, as the files of the server are moved away right after.
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	b.note([sha256.Size]byte(sum.Sum(nil)), h.Name)
	return os.Chtimes(dst, h.ModTime, h.ModTime)
}

// readErr tells an error of reading the backup from one of writing the file.
type readErr struct {
	r   io.Reader
	err error
}

func (e *readErr) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		e.err = err
	}
	return n, err
}
