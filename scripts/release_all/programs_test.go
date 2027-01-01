package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// releaseScript does what scripts/release.sh does, in its order.
func (w *world) releaseScript(version string) error {
	if w.public {
		return errors.New("published already")
	}
	head := w.git(w.root, "rev-parse", "HEAD")
	if w.git(w.root, "status", "--porcelain") != "" || w.git(w.root, "rev-parse", version+"^{commit}") != head {
		return errors.New("not clean, or HEAD is not tagged")
	}
	if w.ref("refs/tags/"+version) != w.git(w.root, "rev-parse", "refs/tags/"+version) {
		return errors.New("GitHub does not have this tag")
	}
	image := func(name string) func() {
		return func() {
			w.images[name+":"+version] = digestOf(name)
			if w.isLatest(version) {
				w.images[name+":latest"] = digestOf(name)
			}
		}
	}
	for _, x := range []struct {
		name   string
		effect func()
	}{
		{"draft", func() { w.draft = true }},
		{"server", image("server")},
		{"agent", image("agent")},
		{"chart", func() { w.charts[version[1:]] = true }},
		{"tag of Go", func() {
			w.git(w.root, "push", "-q", "origin", "refs/tags/"+version+"^{commit}:refs/tags/sdk/go/"+version)
		}},
		{"public", func() {
			w.draft, w.public = false, true
			w.releases = append(w.releases, version)
		}},
	} {
		if err := w.point("release.sh: "+x.name, x.effect); err != nil {
			return err
		}
	}
	return nil
}

func digestOf(name string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(name))) }

func (w *world) isLatest(version string) bool {
	return semver.Prerelease(version) == "" && !slices.ContainsFunc(w.releases, func(x string) bool {
		return semver.Prerelease(x) == "" && semver.Compare(x, version) > 0
	})
}

func (w *world) pnpm(what string) error {
	switch what {
	case "since":
		w.write(w.root+"/"+savedSince, v)
	case "release:save":
		if !w.public {
			return errors.New("no such release")
		}
		w.write(w.root+"/"+savedRelease, `{"tag":"`+v+`"}`)
	}
	return nil
}

// buildClients packs the same files each time, and never the same bytes.
func (w *world) buildClients(dir string) {
	w.builds++
	at := time.Unix(int64(1_700_000_000+1000*w.builds), 0)
	w.write(dir+"/python/platypus_client-2.14.0-py3-none-any.whl", string(zipOf(at, w.clientSrc)))
	w.write(dir+"/python/platypus_client-2.14.0.tar.gz", string(tarOf(at, w.clientSrc)))
	w.write(dir+"/sdk-ts/platypus-client-2.14.0.tgz", string(tarOf(at, w.clientSrc+" in TypeScript")))
}

func zipOf(at time.Time, text string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.CreateHeader(&zip.FileHeader{Name: "client.py", Modified: at})
	if err != nil {
		panic(err)
	}
	_, _ = f.Write([]byte(text))
	_ = z.Close()
	return b.Bytes()
}

func tarOf(at time.Time, text string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	t := tar.NewWriter(z)
	_ = t.WriteHeader(&tar.Header{Name: "package/client", Mode: 0o644, Size: int64(len(text)), ModTime: at})
	_, _ = t.Write([]byte(text))
	_ = t.Close()
	_ = z.Close()
	return b.Bytes()
}

// upload is uv, which sends one file after the other.
func (w *world) upload(c command) error {
	if c.token != goodToken {
		return errors.New("403 Invalid or non-existent authentication information")
	}
	if strings.Contains(c.String(), goodToken) || !strings.Contains(c.String(), "--publish-url https://upload.example/legacy/ ") {
		w.t.Errorf("uv: %s", c)
	}
	for _, file := range c.args {
		if !strings.HasSuffix(file, ".whl") && !strings.HasSuffix(file, ".tar.gz") {
			continue
		}
		name := path.Base(file)
		if w.pypi[name] != nil {
			w.t.Errorf("%s was uploaded twice", name)
		}
		data, err := os.ReadFile(filepath.Join(w.root, file))
		if err != nil {
			return err
		}
		if err := w.point("PyPI gets "+name, func() { w.pypi[name] = data }); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) npmProgram(c command) (string, error) {
	switch c.args[1] {
	case "config":
		if r := w.env["npm registry"]; r != "" {
			return r, nil
		}
		return w.web.URL + "/npm/\n", nil
	case "whoami":
		if w.npmUser == "" {
			return "", errors.New("ENEEDAUTH")
		}
		return w.npmUser + "\n", nil
	case "login":
		w.npmUser = "owner"
	case "publish":
		if w.npmUser == "" || w.npm["2.14.0"] != nil || !c.screen {
			return "", errors.New("npm refuses")
		}
		data, err := os.ReadFile(filepath.Join(w.root, c.args[2]))
		if err != nil {
			return "", err
		}
		w.npm["2.14.0"] = data
		w.npmTags[strings.TrimPrefix(c.args[5], "--tag=")] = "2.14.0"
	}
	return "", nil
}

func (w *world) gh(line string) (string, error) {
	switch {
	case strings.Contains(line, "/releases?"):
		type release struct {
			Tag   string `json:"tag_name"`
			Draft bool   `json:"draft"`
		}
		var all []release
		for _, tag := range w.releases {
			all = append(all, release{tag, false})
		}
		if w.draft {
			all = append(all, release{v, true})
		}
		out, err := json.Marshal(all)
		return string(out), err
	case strings.Contains(line, ".permissions.push"):
		return "true", nil
	case strings.HasSuffix(line, "-i user"):
		return "HTTP/2.0 200 OK\r\nX-Oauth-Scopes: " + or(w.env["gh scopes"], "gist, repo") + "\r\n\r\n{}", nil
	case strings.Contains(line, "immutable-releases"):
		return or(w.env["immutable"], "false"), nil
	case line == "gh --version":
		return "", nil
	}
	return "", fmt.Errorf("the test does not know %s", line)
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func (w *world) goProgram(c command) (string, error) {
	if slices.Contains(c.args, "latest") {
		for _, tag := range strings.Fields(c.stdin) {
			if !slices.Contains(w.releases, tag) {
				w.t.Errorf("%s is not public", tag)
			}
		}
		return fmt.Sprintln(w.isLatest(v)), nil
	}
	return "", nil
}

func (w *world) helm(line string) (string, error) {
	switch {
	case line == "helm env HELM_REGISTRY_CONFIG":
		return w.home + "/helm.json\n", nil // not there: helm then uses the login of docker
	case strings.HasPrefix(line, "helm show chart") && !w.charts["2.14.0"]:
		return "", errors.New("not found")
	}
	return "version: 2.14.0\nappVersion: v2.14.0\n", nil
}

func (w *world) docker(line string) (string, error) {
	if strings.HasPrefix(line, "docker run") && len(w.images) == 0 {
		return "", errors.New("not found")
	}
	return "v2.14.0", nil
}

// serve is GitHub, ghcr.io, PyPI and npm.
func (w *world) serve(out http.ResponseWriter, req *http.Request) {
	release := "/" + repo + "/releases/download/" + v + "/"
	if w.down != "" && strings.HasPrefix(req.URL.Path, w.down) {
		out.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	switch p := req.URL.Path; {
	case strings.HasPrefix(p, release):
		w.asset(out, strings.TrimPrefix(p, release))
	case strings.HasSuffix(p, "/releases/latest/download/compose.yaml"):
		_, _ = fmt.Fprintf(out, "image: ghcr.io/wangyihang/platypus-server:${PLATYPUS_VERSION:-%s}", slices.MaxFunc(w.releases, semver.Compare))
	case p == "/api/user":
		switch req.Header.Get("Authorization") {
		case "Bearer packages":
			out.Header().Set("X-Oauth-Scopes", "write:packages")
		case "Bearer reader":
			out.Header().Set("X-Oauth-Scopes", "read:packages")
		default:
			out.WriteHeader(http.StatusUnauthorized)
		}
	case p == "/ghcr/token":
		if w.private {
			out.WriteHeader(http.StatusForbidden)
		}
		_, _ = out.Write([]byte(`{"token":"anyone"}`))
	case strings.HasPrefix(p, "/ghcr/v2/"+images):
		digest := w.images[strings.Replace(strings.TrimPrefix(p, "/ghcr/v2/"+images), "/manifests/", ":", 1)]
		if digest == "" {
			out.WriteHeader(http.StatusNotFound)
		}
		out.Header().Set("Docker-Content-Digest", digest)
	case strings.HasPrefix(p, "/pypi.org/"):
		w.servePyPI(out, p)
	case strings.HasPrefix(p, "/npm/"):
		w.serveNPM(out, p)
	default:
		w.t.Errorf("the test does not know %s", p)
		out.WriteHeader(http.StatusTeapot)
	}
}

func (w *world) asset(out http.ResponseWriter, name string) {
	if !w.public {
		out.WriteHeader(http.StatusNotFound)
		return
	}
	plain := strings.TrimSuffix(name, ".sig")
	data := map[string]string{
		"checksums.txt":       strings.Repeat("a", 64) + "  platypus-server_linux_amd64\n",
		"agent-manifest.json": "{}",
		"install.sh":          "#!/bin/sh\n",
		"release.json": `{"version":"` + v + `","schema":2,"schema_requires":1,"secure_from":"v2.10.0","images":{"server":"` +
			digestOf("server") + `","agent":"` + digestOf("agent") + `"}}`,
	}[plain]
	if w.otherInstall && name == "install.sh" {
		data = "rm -rf ~"
	}
	if plain != name {
		_, _ = out.Write(ed25519.Sign(w.key, []byte(data)))
		return
	}
	_, _ = out.Write([]byte(data))
}

// hides says whether a registry does not show yet what it has.
func (w *world) hides() bool {
	w.late--
	return w.late >= 0
}

func (w *world) servePyPI(out http.ResponseWriter, p string) {
	if name, ok := strings.CutPrefix(p, "/pypi.org/files/"); ok {
		_, _ = out.Write(w.pypi[name])
		return
	}
	if len(w.pypi) == 0 || w.hides() {
		out.WriteHeader(http.StatusNotFound)
		return
	}
	var files []map[string]any
	for name, data := range w.pypi {
		sum := sha256.Sum256(data)
		files = append(files, map[string]any{"filename": name, "url": w.web.URL + "/pypi.org/files/" + name,
			"digests": map[string]string{"sha256": hex.EncodeToString(sum[:])}})
	}
	_ = json.NewEncoder(out).Encode(map[string]any{"urls": files})
}

func (w *world) serveNPM(out http.ResponseWriter, p string) {
	if version, ok := strings.CutPrefix(p, "/npm/files/"); ok {
		_, _ = out.Write(w.npm[version])
		return
	}
	versions := map[string]any{}
	hides := w.npm["2.14.0"] != nil && w.hides()
	for version, data := range w.npm {
		if hides && version == "2.14.0" {
			continue
		}
		sum := sha512.Sum512(data)
		versions[version] = map[string]any{"dist": map[string]string{"tarball": w.web.URL + "/npm/files/" + version,
			"integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])}}
	}
	var owners []map[string]string
	for _, name := range w.npmOwners {
		owners = append(owners, map[string]string{"name": name})
	}
	_ = json.NewEncoder(out).Encode(map[string]any{"versions": versions, "maintainers": owners})
}
