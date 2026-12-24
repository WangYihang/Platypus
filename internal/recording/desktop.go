package recording

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/desktoprec"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ErrOff says that nothing is recorded now.
var ErrOff = errors.New("recording is off on this server")

// DesktopSession is the recording of one desktop.
type DesktopSession struct {
	*desktoprec.Recording
	ID string

	manager         *Manager
	pictures, input string // in the spool
}

// BeginDesktop begins to record a desktop. Unlike a terminal, one that cannot
// be recorded must not be shown.
func (m *Manager) BeginDesktop(ctx context.Context, in BeginInput) (*DesktopSession, error) {
	if m == nil || !m.Enabled() {
		return nil, ErrOff
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	s := &DesktopSession{ID: id, manager: m, pictures: filepath.Join(m.spool, id+picturesFile), input: filepath.Join(m.spool, id+inputFile)}
	if err := os.MkdirAll(m.spool, 0o700); err != nil {
		return nil, err
	}
	s.Recording, err = desktoprec.Create(s.pictures, s.input, desktoprec.Header{Width: int(in.Cols), Height: int(in.Rows)})
	if err != nil {
		return nil, err
	}
	if in.StartedAt.IsZero() {
		in.StartedAt = time.Now().UTC()
	}
	if err := m.createRow(ctx, id, storage.RecordingOfDesktop, id+picturesFile, in); err != nil {
		_, cerr := s.Close()
		return nil, errors.Join(err, cerr, os.Remove(s.pictures), os.Remove(s.input))
	}
	return s, nil
}

// Finish ends the files, uploads them and completes the row, while the caller
// goes on: Manager.Wait waits for it. failure is why the desktop ended, or "".
func (s *DesktopSession) Finish(failure string) {
	s.manager.wg.Go(func() { s.finish(failure) })
}

func (s *DesktopSession) finish(failure string) {
	stats, err := s.Close()
	if err != nil {
		log.L.Error("desktop_recording_failed", "id", s.ID, "error", err.Error())
		if failure == "" {
			failure = "the recording could not be written to its end"
		}
	}
	status := storage.RecordingStatusCompleted
	if failure != "" {
		status = storage.RecordingStatusFailed
	}
	for _, file := range []string{s.pictures, s.input} {
		if s.manager.upload(s.ID, file) != nil {
			s.manager.retryUpload(s.ID, file, false)
		}
	}
	// The connection of the user may already be gone.
	err = s.manager.db.TerminalRecordings().Finish(context.Background(), s.ID, status, stats.Bytes, stats.Ms, stats.Blocks, failure, time.Now().UTC())
	if err != nil {
		log.L.Error("desktop_recording_row", "id", s.ID, "error", err.Error())
	}
}

// OpenDesktop is the file with the pictures of a desktop. Nothing in it says
// what was typed, beyond what the screen shows.
func (m *Manager) OpenDesktop(ctx context.Context, rec *storage.TerminalRecording) (*objstore.ReadSeeker, objstore.Info, error) {
	return m.openFile(ctx, rec)
}

// OpenDesktopInput is the file with the keys, the pasted texts and the pointer.
// The caller checks that the reader has recordings:read-input.
func (m *Manager) OpenDesktopInput(ctx context.Context, rec *storage.TerminalRecording) (io.ReadCloser, error) {
	key, err := m.Key(rec)
	if err != nil {
		return nil, err
	}
	file, _, err := m.objects.Get(ctx, strings.TrimSuffix(key, picturesFile)+inputFile, nil)
	return file, err
}

// OpenDesktopPointer is only the pointer of that file.
func (m *Manager) OpenDesktopPointer(ctx context.Context, rec *storage.TerminalRecording) (io.ReadCloser, error) {
	file, err := m.OpenDesktopInput(ctx, rec)
	if err != nil {
		return nil, err
	}
	return desktoprec.PointerOnly(file), nil
}
