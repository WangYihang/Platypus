package recording

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/desktoprec"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The recording of a desktop is a folder with its id, in the spool and in the
// store, with the parts of its two files (internal/desktoprec). Each part goes to
// the store when it is complete.

// DesktopSession is the recording of one desktop.
type DesktopSession struct {
	*desktoprec.Recording
	ID string

	manager *Manager
	done    func() // Manager.Wait waits for it, from the beginning
	dir     string // in the spool
	parts   sync.WaitGroup

	uploading sync.Mutex // one at a time
	mu        sync.Mutex
	complete  []string // parts that are not in the store yet
}

// BeginDesktop begins to record a desktop, also if recording was turned off
// just now: the user was told that it is on.
func (m *Manager) BeginDesktop(ctx context.Context, in BeginInput) (s *DesktopSession, err error) {
	id, err := newID()
	if err != nil {
		return nil, err
	}
	done := m.pending.begin()
	defer func() {
		if err != nil {
			done()
		}
	}()
	s = &DesktopSession{ID: id, manager: m, done: done, dir: filepath.Join(m.spool, id)}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	s.Recording, err = desktoprec.Create(s.dir, desktoprec.Header{Width: int(in.Cols), Height: int(in.Rows)}, s.store)
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(s.dir))
	}
	if in.StartedAt.IsZero() {
		in.StartedAt = time.Now().UTC()
	}
	if err := m.createRow(ctx, id, storage.RecordingOfDesktop, id+"/", in); err != nil {
		_, cerr := s.Close()
		s.parts.Wait()
		return nil, errors.Join(err, cerr, os.RemoveAll(s.dir))
	}
	return s, nil
}

// store uploads a part, and those before it that could not be, while the
// recording goes on.
func (s *DesktopSession) store(part string) {
	s.mu.Lock()
	s.complete = append(s.complete, part)
	s.mu.Unlock()
	s.parts.Go(func() { s.upload() })
}

// upload returns whether all complete parts are in the store.
func (s *DesktopSession) upload() bool {
	s.uploading.Lock()
	defer s.uploading.Unlock()
	s.mu.Lock()
	parts := s.complete
	s.complete = nil
	s.mu.Unlock()
	var left []string
	for _, part := range parts {
		if s.manager.upload(s.ID, part) != nil {
			left = append(left, part)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.complete = append(left, s.complete...)
	return len(s.complete) == 0
}

// Finish ends the files, uploads them and completes the row, while the caller
// goes on: Manager.Wait waits for it. failure is why the desktop ended, or "".
func (s *DesktopSession) Finish(failure string) {
	go func() {
		defer s.done()
		s.finish(failure)
	}()
}

func (s *DesktopSession) finish(failure string) {
	stats, err := s.Close()
	if err != nil {
		log.L.Error("desktop_recording_failed", "id", s.ID, "error", err.Error())
	}
	s.parts.Wait()
	s.upload() // who sees the row as finished can play it
	if missing := whatIsMissing(stats, err); failure == "" {
		failure = missing
	} else if missing != "" {
		failure += "; " + missing
	}
	status := storage.RecordingStatusCompleted
	if failure != "" {
		status = storage.RecordingStatusFailed
	}
	// The connection of the user may already be gone.
	rerr := s.manager.db.TerminalRecordings().Finish(context.Background(), s.ID, status, stats.Bytes, stats.Ms, stats.Blocks, failure, time.Now().UTC())
	if rerr != nil {
		log.L.Error("desktop_recording_row", "id", s.ID, "error", rerr.Error())
	}
	delay := uploadRetryDelay
	for range uploadRetries {
		if s.upload() {
			_ = os.Remove(s.dir) // it stays if something is left for RecoverSpool
			return
		}
		time.Sleep(delay)
		delay *= 2
	}
	log.L.Error("recording_upload_gave_up", "id", s.ID, "spool", s.dir, "hint", "the parts stay in the spool and are uploaded at the next server start")
}

// whatIsMissing says what a recording could not keep, or "".
func whatIsMissing(st desktoprec.Stats, err error) string {
	switch {
	case err != nil:
		return "the end could not be written: it is completed when the server starts again"
	case st.Missed > 0:
		return missingText("the picture", wholeSeconds(float64(st.Missed)/1000))
	case st.InputLost:
		return "a part of the input is missing, as it could not be written"
	}
	return ""
}

// recoverDesktop completes a recording that a crash left in the spool.
func (m *Manager) recoverDesktop(id string) (uploaded int, err error) {
	dir := filepath.Join(m.spool, id)
	stats, repaired, err := desktoprec.Repair(dir)
	if err != nil {
		return 0, err
	}
	if repaired {
		if err := m.db.TerminalRecordings().Measured(context.Background(), id, stats.Bytes, stats.Ms, stats.Blocks); err != nil {
			return 0, err
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	for _, file := range files {
		if contentTypes[filepath.Ext(file.Name())] == "" {
			continue
		}
		if err := m.upload(id, filepath.Join(dir, file.Name())); err != nil {
			return uploaded, err
		}
		uploaded++
	}
	return uploaded, os.Remove(dir)
}

// filesOf are the parts of a desktop in the store, in order.
func (m *Manager) filesOf(ctx context.Context, rec *storage.TerminalRecording) ([]objstore.Info, error) {
	key, err := m.Key(rec)
	if err != nil {
		return nil, err
	}
	var files []objstore.Info
	err = m.objects.List(ctx, key+"/", func(info objstore.Info) error {
		files = append(files, info)
		return nil
	})
	return files, err
}

// openParts reads the parts with an ending as one file.
func (m *Manager) openParts(ctx context.Context, rec *storage.TerminalRecording, ending string) (*Joined, error) {
	all, err := m.filesOf(ctx, rec)
	if err != nil {
		return nil, err
	}
	var files []objstore.Info
	var stored int64
	for _, file := range all {
		stored += file.Size
		if strings.HasSuffix(file.Key, ending) {
			files = append(files, file)
		}
	}
	if stored < rec.SizeBytes { // nothing else tells that the last parts are missing
		return nil, fmt.Errorf("%d of %d bytes are in the store: %w", stored, rec.SizeBytes, objstore.ErrNotExist)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no parts: %w", objstore.ErrNotExist)
	}
	for i, file := range files {
		if n, err := strconv.Atoi(strings.TrimSuffix(path.Base(file.Key), ending)); err != nil || n != i+1 {
			return nil, fmt.Errorf("part %d is not in the store: %w", i+1, objstore.ErrNotExist)
		}
	}
	return newJoined(ctx, m.objects, files), nil
}

// OpenDesktop is the file with the pictures of a desktop. Nothing in it says
// what was typed, beyond what the screen shows.
func (m *Manager) OpenDesktop(ctx context.Context, rec *storage.TerminalRecording) (*Joined, error) {
	return m.openParts(ctx, rec, desktoprec.PicturesEnding)
}

// OpenDesktopInput is the file with the keys, the pasted texts and the pointer.
// The caller checks that the reader has recordings:read-input.
func (m *Manager) OpenDesktopInput(ctx context.Context, rec *storage.TerminalRecording) (io.ReadCloser, error) {
	return m.openParts(ctx, rec, desktoprec.InputEnding)
}

// OpenDesktopPointer is only the pointer of that file.
func (m *Manager) OpenDesktopPointer(ctx context.Context, rec *storage.TerminalRecording) (io.ReadCloser, error) {
	file, err := m.OpenDesktopInput(ctx, rec)
	if err != nil {
		return nil, err
	}
	return desktoprec.PointerOnly(file), nil
}
