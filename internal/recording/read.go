package recording

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ErrNoLinks: there is no link to this file that works without a sign-in.
var ErrNoLinks = errors.New("recording: the store makes no links")

// Open streams a recording without what was typed. All readers use it, except
// the two below.
func (m *Manager) Open(ctx context.Context, rec *storage.TerminalRecording) (io.ReadCloser, error) {
	keys, err := m.castKeys(rec)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		var cast io.ReadCloser
		cast, _, err = m.objects.Get(ctx, key, nil)
		if errors.Is(err, objstore.ErrNotExist) {
			continue
		}
		if err == nil && isPacked(key) {
			cast, err = newUnpackedStream(cast)
		}
		if err != nil {
			return nil, err
		}
		return newWithoutInput(cast), nil
	}
	return nil, err
}

// OpenWithInput is the complete file. The caller checks that the reader has
// recordings:read-input.
func (m *Manager) OpenWithInput(ctx context.Context, rec *storage.TerminalRecording) (io.ReadSeekCloser, objstore.Info, error) {
	info, err := m.statCast(ctx, rec)
	if err != nil {
		return nil, objstore.Info{}, err
	}
	if !isPacked(info.Key) {
		return objstore.NewReadSeeker(ctx, m.objects, info.Key, info.Size), info, nil
	}
	file, err := openUnpacked(ctx, m.objects, info)
	return file, info, err
}

// castKeys are where the file of a terminal may be: the plain file goes just
// before the row names the packed one (pack.go).
func (m *Manager) castKeys(rec *storage.TerminalRecording) ([]string, error) {
	key, err := m.Key(rec)
	if err != nil || isPacked(key) {
		return []string{key}, err
	}
	return []string{key, key + packedEnding}, nil
}

func isPacked(key string) bool { return strings.HasSuffix(key, packedEnding) }

func (m *Manager) statCast(ctx context.Context, rec *storage.TerminalRecording) (info objstore.Info, err error) {
	keys, err := m.castKeys(rec)
	if err != nil {
		return info, err
	}
	for _, key := range keys {
		if info, err = m.objects.Stat(ctx, key); !errors.Is(err, objstore.ErrNotExist) {
			break
		}
	}
	return info, err
}

// LinkWithInput is a link to the complete file in the store, for who may call
// OpenWithInput. A packed file is sent with the Content-Encoding zstd, so that
// the browser saves the cast; without unpacks, which says that it does, there is
// no link.
func (m *Manager) LinkWithInput(ctx context.Context, rec *storage.TerminalRecording, ttl time.Duration, filename string, unpacks bool) (string, error) {
	p, ok := m.objects.(objstore.Presigner)
	if !ok {
		return "", ErrNoLinks
	}
	info, err := m.statCast(ctx, rec)
	if err != nil {
		return "", err
	}
	as := objstore.SentAs{Filename: filename}
	if isPacked(info.Key) {
		if !unpacks {
			return "", ErrNoLinks
		}
		as.Type, as.Encoding = contentTypes[castFile], "zstd"
	}
	return p.PresignGet(ctx, info.Key, ttl, as)
}
