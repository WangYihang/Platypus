package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/releases"
)

// stranger looks at the release as somebody without any login does. What was
// uploaded a moment ago may need a little time.
func (r *release) stranger(ctx context.Context) error {
	checks := []struct {
		name string
		do   func(context.Context) error
	}{
		{"signed files of the GitHub Release", r.seeAssets},
		{"images, by the digests in release.json", r.seeImages},
		{"chart", r.seeChart},
		{"tag of the Go client", r.seeGoTag},
		{"install.sh on this machine", r.seeInstall},
		{"both images start", r.seeContainers},
	}
	for _, c := range checks {
		if r.dry {
			r.say("  would look: %s", c.name)
			continue
		}
		var err error
		for try := range 4 {
			if try > 0 {
				r.pause(ctx, 20*time.Second)
			}
			if err = c.do(ctx); err == nil || ctx.Err() != nil {
				break
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
		r.say("  %s: good", c.name)
	}
	return nil
}

func (r *release) assets() (*releases.Client, error) {
	key, err := releases.ParsePublicKey(r.file("scripts/release-signing.pub"))
	if err != nil {
		return nil, err
	}
	return &releases.Client{URL: releases.ReleaseURL(r.at.github, repo, r.version), Key: key, HTTP: r.http}, nil
}

func (r *release) seeAssets(ctx context.Context) error {
	c, err := r.assets()
	if err != nil {
		return err
	}
	sums, err := c.Checksums(ctx)
	if err != nil {
		return err
	}
	if len(sums) == 0 {
		return fmt.Errorf("checksums.txt is empty")
	}
	if _, _, err := c.Signed(ctx, releases.AgentManifestAsset); err != nil {
		return err
	}
	if _, err := c.Release(ctx, r.version); err != nil {
		return err
	}
	if !r.state.latest {
		return nil
	}
	a, err := r.get(ctx, r.at.github+"/"+repo+"/releases/latest/download/compose.yaml")
	if err != nil {
		return err
	}
	if a.status != http.StatusOK || !strings.Contains(string(a.body), ":"+r.version) && !strings.Contains(string(a.body), ":-"+r.version) {
		return fmt.Errorf("releases/latest/download/compose.yaml does not name %s (HTTP %d)", r.version, a.status)
	}
	return nil
}

func (r *release) seeImages(ctx context.Context) error {
	c, err := r.assets()
	if err != nil {
		return err
	}
	described, err := c.Release(ctx, r.version)
	if err != nil {
		return err
	}
	tags := []string{r.version}
	if r.state.latest {
		tags = append(tags, "latest")
	}
	for _, name := range []string{"server", "agent"} {
		for _, tag := range tags {
			digest, err := r.imageDigest(ctx, images+name, tag)
			if err != nil {
				return err
			}
			if digest != described.Images[name] {
				return fmt.Errorf("ghcr.io/%s%s:%s is %s, and the signed release.json says %q: something else pushed it", images, name, tag, digest, described.Images[name])
			}
		}
	}
	return nil
}

func (r *release) imageDigest(ctx context.Context, name, tag string) (string, error) {
	private := fmt.Errorf("ghcr.io/%s is not public: on its page, Package settings → Change visibility → Public (once for a new package)", name)
	a, err := r.get(ctx, r.at.ghcr+"/token?service=ghcr.io&scope=repository:"+name+":pull")
	if err != nil {
		return "", err
	}
	var login struct{ Token string }
	if a.status != http.StatusOK || json.Unmarshal(a.body, &login) != nil {
		return "", private
	}
	a, err = r.get(ctx, r.at.ghcr+"/v2/"+name+"/manifests/"+tag, "Authorization", "Bearer "+login.Token,
		"Accept", "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json")
	switch {
	case err != nil:
		return "", err
	case a.status == http.StatusUnauthorized || a.status == http.StatusForbidden:
		return "", private
	case a.status != http.StatusOK:
		return "", fmt.Errorf("ghcr.io/%s:%s: HTTP %d", name, tag, a.status)
	}
	return a.header.Get("Docker-Content-Digest"), nil
}

// strangerHome is an empty place for the settings of docker, helm and a shell.
func strangerHome() (string, func(), error) {
	dir, err := os.MkdirTemp("", "platypus-stranger-")
	return dir, func() { _ = os.RemoveAll(dir) }, err
}

func (r *release) seeChart(ctx context.Context) error {
	home, remove, err := strangerHome()
	if err != nil {
		return err
	}
	defer remove()
	out, err := r.do(ctx, command{stranger: true, args: []string{"helm", "show", "chart", "oci://ghcr.io/" + chart, "--version", r.bare},
		env: []string{"HOME=" + home, "DOCKER_CONFIG=" + home, "HELM_REGISTRY_CONFIG=" + filepath.Join(home, "helm.json")}})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "appVersion: "+r.version+"\n") {
		return fmt.Errorf("the chart %s does not have appVersion %s", r.bare, r.version)
	}
	return nil
}

func (r *release) seeGoTag(ctx context.Context) error {
	refs, err := r.remoteRefs(ctx)
	if err != nil {
		return err
	}
	want, got := tagOf(refs, r.version).commit, tagOf(refs, "sdk/go/"+r.version).commit
	if want == "" || got != want {
		return fmt.Errorf("sdk/go/%s is on %q, not on the commit of the release", r.version, got)
	}
	return nil
}

// seeInstall runs the install.sh that people get with this release.
func (r *release) seeInstall(ctx context.Context) error {
	home, remove, err := strangerHome()
	if err != nil {
		return err
	}
	defer remove()
	a, err := r.get(ctx, releases.ReleaseURL(r.at.github, repo, r.version)+"/install.sh")
	if err != nil {
		return err
	}
	ours, err := r.do(ctx, command{args: []string{"git", "show", r.version + ":scripts/install.sh"}})
	if err != nil {
		return err
	}
	// It is not in checksums.txt, so it is compared before it runs.
	if a.status != http.StatusOK || string(a.body) != ours {
		return fmt.Errorf("the release has another install.sh than its tag (HTTP %d)", a.status)
	}
	if _, err := r.do(ctx, command{stranger: true, stdin: ours, args: []string{"sh"},
		env: []string{"HOME=" + home, "PLATYPUS_VERSION=" + r.version, "PLATYPUS_INSTALL_DIR=" + home}}); err != nil {
		return err
	}
	out, err := r.do(ctx, command{stranger: true, env: []string{"HOME=" + home}, args: []string{filepath.Join(home, "platypus-server"), "--version"}})
	if err == nil && !strings.Contains(out, r.version) {
		err = fmt.Errorf("the installed server says %q", strings.TrimSpace(out))
	}
	return err
}

// seeContainers pulls without a login. With an empty configuration docker would
// not find Docker Desktop or Colima either, so it gets the address.
func (r *release) seeContainers(ctx context.Context) error {
	host, err := r.read(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil {
		return err
	}
	home, remove, err := strangerHome()
	if err != nil {
		return err
	}
	defer remove()
	for _, name := range []string{"server", "agent"} {
		image := "ghcr.io/" + images + name + ":" + r.version
		out, err := r.do(ctx, command{stranger: true, args: []string{"docker", "run", "--rm", "--pull", "always", image, "--version"},
			env: []string{"HOME=" + home, "DOCKER_CONFIG=" + home, "DOCKER_HOST=" + host}})
		if err != nil {
			return err
		}
		if !strings.Contains(out, r.version) {
			return fmt.Errorf("%s says %q", image, strings.TrimSpace(out))
		}
	}
	return nil
}
