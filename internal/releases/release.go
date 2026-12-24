package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"golang.org/x/mod/semver"
)

// ReleaseAsset is signed like the checksums.
const ReleaseAsset = "release.json"

// Release is what a server has to know of a version before it upgrades to it.
type Release struct {
	Version string `json:"version"`
	// Schema is the highest migration of the version.
	Schema int64 `json:"schema"`
	// SchemaRequires is the oldest schema a server must know to run on the
	// database that this version leaves behind: an older one cannot go back
	// without a backup.
	SchemaRequires int64 `json:"schema_requires"`
	// SecureFrom is the oldest version without a security problem that is
	// known and fixed.
	SecureFrom string `json:"secure_from"`
	// Images has the digest of the image platypus-<name>, for all platforms.
	Images map[string]string `json:"images"`
}

var digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Check finds what cannot be right in a release.json.
func (r *Release) Check() error {
	switch {
	case !semver.IsValid(r.Version):
		return fmt.Errorf("%q is not a version", r.Version)
	case !semver.IsValid(r.SecureFrom) || semver.Compare(r.SecureFrom, r.Version) > 0:
		return fmt.Errorf("secure_from %q is not this version or an older one", r.SecureFrom)
	case r.Schema <= 0 || r.SchemaRequires < 0 || r.SchemaRequires > r.Schema:
		return errors.New("the schema versions make no sense")
	}
	for name, d := range r.Images {
		if !digest.MatchString(d) {
			return fmt.Errorf("image %s: %q is not a digest", name, d)
		}
	}
	return nil
}

// ParseRelease reads a release.json whose signature was checked. The file must
// be of version: the signed one of another release does not do.
func ParseRelease(data []byte, version string) (*Release, error) {
	r := &Release{}
	if err := json.Unmarshal(data, r); err != nil {
		return nil, fmt.Errorf("releases: %s: %w", ReleaseAsset, err)
	}
	if r.Version != version {
		return nil, fmt.Errorf("releases: %s is of %s, not of %s", ReleaseAsset, r.Version, version)
	}
	if err := r.Check(); err != nil {
		return nil, fmt.Errorf("releases: %s: %w", ReleaseAsset, err)
	}
	return r, nil
}

// Release fetches and verifies the release.json of version, which c.URL is of.
func (c *Client) Release(ctx context.Context, version string) (*Release, error) {
	data, _, err := c.Signed(ctx, ReleaseAsset)
	if err != nil {
		return nil, err
	}
	return ParseRelease(data, version)
}
