package vulnerabilities

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/storage"
)

// ErrNotCompared is for a host whose packages cannot be compared now.
var ErrNotCompared = errors.New("the packages of the host cannot be compared")

// one is a comparison of a single host, with its row.
func one(ctx context.Context, db *storage.DB, hostID string) (*comparison, *storage.ComparedHost, error) {
	u := NewUpdater(db, nil, nil, "", nil)
	h, err := u.repo.ComparedHost(ctx, hostID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil, ErrNotCompared
	}
	if err != nil {
		return nil, nil, err
	}
	sources, err := u.repo.Sources(ctx)
	if err != nil {
		return nil, nil, err
	}
	if s, _ := ReleaseOf(h.Platform, h.Version); s == nil || sources[s.ID] == nil || h.Off || h.List == "" {
		return nil, nil, ErrNotCompared
	}
	return &comparison{Updater: u, sources: sources}, h, nil
}

// Compare compares the stored packages of a host now, without waiting for the
// turn of the Updater, and stores the result as it does.
func Compare(ctx context.Context, db *storage.DB, hostID string) error {
	c, h, err := one(ctx, db, hostID)
	if err != nil {
		return err
	}
	if _, err := c.host(ctx, h); err != nil {
		return err
	}
	check, err := c.repo.Check(ctx, hostID)
	if err == nil && check.State != storage.VulnerabilitiesCompared && check.State != storage.VulnerabilitiesOldPlugin {
		return ErrNotCompared
	}
	return err
}

// Expected is what a comparison would find.
type Expected struct {
	Found []*storage.VulnerablePackage
	// Versions are those of the packages by the names that Found has.
	Versions map[string]string
}

// Expect compares a host as if change were made to its stored packages, and
// stores nothing.
func Expect(ctx context.Context, db *storage.DB, hostID string, change func([]Package) []Package) (*Expected, error) {
	c, h, err := one(ctx, db, hostID)
	if err != nil {
		return nil, err
	}
	s, name := ReleaseOf(h.Platform, h.Version)
	d, err := c.release(ctx, s, name)
	if err != nil {
		return nil, err
	}
	if !d.there {
		return nil, ErrNotCompared
	}
	list, err := c.installed(ctx, hostID)
	if err != nil {
		return nil, err
	}
	versions, _ := d.judged(change(list.Items))
	if err := c.load(ctx, d, versions); err != nil {
		return nil, err
	}
	out := &Expected{Found: d.match(versions), Versions: map[string]string{}}
	for _, v := range versions {
		if out.Versions[v.item] == "" {
			out.Versions[v.item] = v.version
		}
	}
	return out, nil
}
