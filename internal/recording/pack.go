package recording

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"path"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The recording of a terminal is packed in the background after its shell ended:
// see packed.go. The order of the steps makes that safe to stop anywhere:
//
//  1. The packed file is stored, read back and compared.
//  2. The plain file is deleted.
//  3. The row gets the name and the size of the packed file.
//
// So a row that names the packed file has it. One that names the plain file has
// that, or after step 2 the packed one, and packing it again does step 3.

const (
	// packWaiting is how many recordings may wait to be packed. What does not
	// fit, or fails, is packed with the old ones.
	packWaiting = 1024
	// packOldEvery is how often the old ones are looked for.
	packOldEvery = 24 * time.Hour
	packOldBatch = 200
	// packOldAfter leaves a recording to the replica on which it ended.
	packOldAfter = time.Hour
	// packRest is how many times as long as it took to pack an old one the
	// server then does nothing: a fifth of one processor at most.
	packRest = 4
	// packEnough failures end the search for today: the disk may be full.
	packEnough = 20
)

// packLater has a finished recording packed soon.
func (m *Manager) packLater(id string) {
	select {
	case m.toPack <- id:
	default:
	}
}

// RunPacker packs the recordings that end on this replica, until ctx ends.
func (m *Manager) RunPacker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-m.toPack:
			_ = m.packOrLog(ctx, id)
		}
	}
}

// packOrLog is Pack, for which a file that was lost, or is not uploaded yet, is
// no error.
func (m *Manager) packOrLog(ctx context.Context, id string) error {
	err := m.Pack(ctx, id)
	if err == nil || errors.Is(err, objstore.ErrNotExist) {
		return nil
	}
	if ctx.Err() == nil {
		log.L.Warn("recording_pack_failed", "id", id, "error", err.Error())
	}
	return err
}

// RunOldPacker packs the recordings that nothing else packed: those of older
// versions, and what a stopped server left. Run it on one replica only.
func (m *Manager) RunOldPacker(ctx context.Context) {
	for wait := time.Minute; sleep(ctx, wait); wait = packOldEvery {
		if err := m.packOld(ctx); err != nil && ctx.Err() == nil {
			log.L.Warn("recordings_not_packed", "error", err.Error())
		}
	}
}

func (m *Manager) packOld(ctx context.Context) error {
	failed, after, ended := 0, "", time.Now().Add(-packOldAfter)
	for {
		ids, err := m.db.TerminalRecordings().ListUnpacked(ctx, ended, after, packOldBatch)
		if err != nil || len(ids) == 0 {
			return err
		}
		after = ids[len(ids)-1]
		for _, id := range ids {
			began := time.Now()
			if m.packOrLog(ctx, id) != nil {
				failed++
			}
			if failed == packEnough {
				return errTooMany
			}
			if !sleep(ctx, packRest*time.Since(began)) {
				return ctx.Err()
			}
		}
	}
}

var errTooMany = errors.New("too many could not be packed; it is tried again tomorrow")

// sleep returns false when ctx ends.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// Pack packs one recording. One that is packed, or still open, stays as it is.
func (m *Manager) Pack(ctx context.Context, id string) error {
	m.packing.Lock()
	defer m.packing.Unlock()
	repo := m.db.TerminalRecordings()
	rec, err := repo.Get(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		return nil // deleted meanwhile
	}
	if err != nil {
		return err
	}
	if rec.Kind != storage.RecordingOfTerminal || rec.Status == storage.RecordingStatusRecording {
		return nil
	}
	plain, err := m.Key(rec)
	if err != nil {
		return err
	}
	if already, ok := strings.CutSuffix(plain, packedEnding); ok {
		return m.objects.Delete(ctx, already) // uploaded once more, from the spool of a server that was stopped
	}
	info, err := m.storePacked(ctx, plain)
	if errors.Is(err, objstore.ErrNotExist) {
		info, err = m.objects.Stat(ctx, plain+packedEnding) // stopped after step 2
	}
	if err != nil {
		return err
	}
	if err := m.objects.Delete(ctx, plain); err != nil {
		return err
	}
	err = repo.Packed(ctx, id, path.Base(info.Key), info.Size)
	if errors.Is(err, storage.ErrNotFound) { // deleted meanwhile, maybe before the packed file was there
		return m.objects.Delete(ctx, info.Key)
	}
	return err
}

// storePacked stores the packed file beside the plain one, and compares what is
// read back from it.
func (m *Manager) storePacked(ctx context.Context, plain string) (objstore.Info, error) {
	cast, was, err := m.objects.Get(ctx, plain, nil)
	if err != nil {
		return objstore.Info{}, err
	}
	defer func() { _ = cast.Close() }()
	src := &measured{sum: sha256.New(), r: cast}
	from, to := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := writePacked(to, src)
		if err == nil && src.n != was.Size {
			err = fmt.Errorf("read %d of %d bytes", src.n, was.Size)
		}
		_ = to.CloseWithError(err)
	}()
	info, err := m.objects.Put(ctx, plain+packedEnding, from, -1, objstore.PutOptions{ContentType: contentTypes[packedEnding]})
	_ = from.Close()
	<-done // nobody uses src any more
	if err != nil {
		return objstore.Info{}, err
	}
	return info, m.compare(ctx, info, src)
}

// compare reads a packed file as a download does.
func (m *Manager) compare(ctx context.Context, info objstore.Info, want *measured) error {
	file, err := openUnpacked(ctx, m.objects, info)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	got := &measured{sum: sha256.New(), r: file}
	if _, err := io.Copy(io.Discard, got); err != nil {
		return fmt.Errorf("read back %s: %w", info.Key, err)
	}
	if got.n != want.n || string(got.sum.Sum(nil)) != string(want.sum.Sum(nil)) {
		return fmt.Errorf("%s is not what was packed", info.Key)
	}
	return nil
}

// measured is a reader that counts and sums what passes.
type measured struct {
	r   io.Reader
	sum hash.Hash
	n   int64
}

func (m *measured) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.n += int64(n)
	_, _ = m.sum.Write(p[:n])
	return n, err
}
