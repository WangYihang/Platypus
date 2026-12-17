package objstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// CopyOptions tune Copy.
type CopyOptions struct {
	// Verify re-reads every copied object from the destination and
	// compares its sha256 with the source's. Without it a copy is
	// checked by size (the S3 client checksums each part in transit).
	Verify bool
	// DryRun lists what would be copied without writing.
	DryRun bool
	// Progress, when set, is told about every object.
	Progress func(key string, size int64, action CopyAction)
}

// CopyAction is what Copy did with one object.
type CopyAction string

// Copy actions.
const (
	CopyCopied  CopyAction = "copied"
	CopySkipped CopyAction = "skipped" // already at the destination
	CopyPending CopyAction = "would copy"
)

// CopyStats sums a Copy run.
type CopyStats struct {
	Copied, Skipped int
	Bytes           int64
}

// ErrMismatch reports a destination object that differs from its
// source after the copy.
var ErrMismatch = errors.New("objstore: copy verification failed")

// Copy copies every object under each prefix from src to dst. It is
// idempotent: an object already at dst with the same size and sha256
// (recorded as metadata at the destination, or recomputed with
// Verify) is skipped, so an interrupted run can simply be repeated.
// Copy stops at the first failure.
func Copy(ctx context.Context, src, dst Store, prefixes []string, opts CopyOptions) (CopyStats, error) {
	var stats CopyStats
	for _, prefix := range prefixes {
		err := src.List(ctx, prefix, func(info Info) error {
			action, err := copyOne(ctx, src, dst, info, opts)
			if err != nil {
				return err
			}
			switch action {
			case CopySkipped:
				stats.Skipped++
			default:
				stats.Copied++
				stats.Bytes += info.Size
			}
			if opts.Progress != nil {
				opts.Progress(info.Key, info.Size, action)
			}
			return nil
		})
		if err != nil {
			return stats, err
		}
	}
	return stats, nil
}

func copyOne(ctx context.Context, src, dst Store, info Info, opts CopyOptions) (CopyAction, error) {
	sum, err := hashObject(ctx, src, info.Key)
	if err != nil {
		return "", err
	}
	if same, err := alreadyCopied(ctx, dst, info.Key, info.Size, sum, opts.Verify); err != nil || same {
		return CopySkipped, err
	}
	if opts.DryRun {
		return CopyPending, nil
	}
	r, sinfo, err := src.Get(ctx, info.Key, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	h := sha256.New()
	put, err := dst.Put(ctx, info.Key, io.TeeReader(r, h), sinfo.Size, PutOptions{ContentType: sinfo.ContentType, SHA256: sum})
	if err != nil {
		return "", err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum || put.Size != sinfo.Size {
		return "", fmt.Errorf("%w: %s changed while copying", ErrMismatch, info.Key)
	}
	if same, err := alreadyCopied(ctx, dst, info.Key, info.Size, sum, opts.Verify); err != nil || !same {
		if err == nil {
			err = fmt.Errorf("%w: %s differs at the destination", ErrMismatch, info.Key)
		}
		return "", err
	}
	return CopyCopied, nil
}

// alreadyCopied reports whether dst holds key with the given size and
// sha256: from its recorded metadata, or by reading it when verify is
// set or the destination keeps no checksum.
func alreadyCopied(ctx context.Context, dst Store, key string, size int64, sum string, verify bool) (bool, error) {
	info, err := dst.Stat(ctx, key)
	if errors.Is(err, ErrNotExist) {
		return false, nil
	}
	if err != nil || info.Size != size {
		return false, err
	}
	if info.SHA256 != "" && !verify {
		return info.SHA256 == sum, nil
	}
	got, err := hashObject(ctx, dst, key)
	if err != nil {
		return false, err
	}
	return got == sum, nil
}

// HashObject returns the lowercase hex sha256 of an object, streaming.
func HashObject(ctx context.Context, s Store, key string) (string, error) {
	return hashObject(ctx, s, key)
}

func hashObject(ctx context.Context, s Store, key string) (string, error) {
	r, _, err := s.Get(ctx, key, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", fmt.Errorf("objstore: read %s: %w", key, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
