package recording

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ErrNoLinks: the store cannot make links that work without a sign-in.
var ErrNoLinks = errors.New("recording: the store makes no links")

// Open streams a recording without what was typed. All readers use it, except
// the two below.
func (m *Manager) Open(ctx context.Context, rec *storage.TerminalRecording) (io.ReadCloser, error) {
	key, err := m.Key(rec)
	if err != nil {
		return nil, err
	}
	cast, _, err := m.objects.Get(ctx, key, nil)
	if err != nil {
		return nil, err
	}
	return newWithoutInput(cast), nil
}

// OpenWithInput is the complete file. The caller checks that the reader has
// recordings:read-input.
func (m *Manager) OpenWithInput(ctx context.Context, rec *storage.TerminalRecording) (*objstore.ReadSeeker, objstore.Info, error) {
	return m.openFile(ctx, rec)
}

func (m *Manager) openFile(ctx context.Context, rec *storage.TerminalRecording) (*objstore.ReadSeeker, objstore.Info, error) {
	key, err := m.Key(rec)
	if err != nil {
		return nil, objstore.Info{}, err
	}
	info, err := m.objects.Stat(ctx, key)
	if err != nil {
		return nil, objstore.Info{}, err
	}
	return objstore.NewReadSeeker(ctx, m.objects, key, info.Size), info, nil
}

// LinkWithInput is a link to the complete file in the store, for who may call
// OpenWithInput.
func (m *Manager) LinkWithInput(ctx context.Context, rec *storage.TerminalRecording, ttl time.Duration, filename string) (string, error) {
	p, ok := m.objects.(objstore.Presigner)
	if !ok {
		return "", ErrNoLinks
	}
	key, err := m.Key(rec)
	if err != nil {
		return "", err
	}
	if _, err := m.objects.Stat(ctx, key); err != nil {
		return "", err
	}
	return p.PresignGet(ctx, key, ttl, filename)
}
