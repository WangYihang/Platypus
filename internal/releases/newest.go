package releases

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"golang.org/x/mod/semver"
)

// APIURL is GitHub's API, which stays the same when the repository is renamed.
var APIURL = "https://api.github.com"

// Newest asks GitHub for the highest version that a server of version running
// should hear of: a release candidate hears of candidates and final versions,
// every other one of final versions only. It is "" when none is newer. The
// request says nothing about the server.
func Newest(ctx context.Context, client *http.Client, repo, running string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, APIURL+"/repos/"+repo+"/releases?per_page=10", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "platypus-server")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("releases: %s: HTTP %d", req.URL.Host, resp.StatusCode)
	}
	var list []struct {
		Tag   string `json:"tag_name"`
		Draft bool   `json:"draft"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxDocumentBytes)).Decode(&list); err != nil {
		return "", fmt.Errorf("releases: list of releases: %w", err)
	}
	newest := running
	for _, r := range list {
		candidate := semver.Prerelease(r.Tag) != ""
		if semver.IsValid(r.Tag) && !r.Draft && semver.Compare(r.Tag, newest) > 0 &&
			(!candidate || semver.Prerelease(running) != "") {
			newest = r.Tag
		}
	}
	if newest == running {
		return "", nil
	}
	return newest, nil
}
