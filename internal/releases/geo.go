package releases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// FetchFiles downloads each named asset listed in the release's signed
// checksums into dir, skipping files already there. It returns the
// names it wrote. Used for the ip2region geo databases, which releases
// publish next to the binaries.
func (c *Client) FetchFiles(ctx context.Context, dir string, names ...string) ([]string, error) {
	var missing []string
	for _, n := range names {
		if !fileExists(filepath.Join(dir, n)) {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	sums, err := c.Checksums(ctx)
	if err != nil {
		return nil, err
	}
	var wrote []string
	var errs []error
	for _, n := range missing {
		if err := c.DownloadListed(ctx, sums, n, filepath.Join(dir, n)); err != nil {
			errs = append(errs, err)
			continue
		}
		wrote = append(wrote, n)
	}
	return wrote, errors.Join(errs...)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// fileSHA256 is the hex sha256 of a file, or "" when it can't be read.
func fileSHA256(p string) string {
	f, err := os.Open(p) //nolint:gosec // G304: path built from a verified manifest
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
