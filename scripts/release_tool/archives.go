package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const composeArchive = "platypus-compose.tar.gz"

// entry is a file of an archive, or a folder when the name ends in "/".
type entry struct {
	name string
	data []byte
}

// writeCompose writes the Compose files of a release into out: compose.yaml,
// the quick setup, and the full one as an archive. Both name version. deploy is
// the folder deploy/ of the repository; the archive keeps its layout, as the
// Compose file mounts ../grafana.
func writeCompose(deploy, version, out string, at time.Time) error {
	quick, err := withVersion(filepath.Join(deploy, "compose/quick/compose.yaml"), version)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "compose.yaml"), quick, 0o644); err != nil { //nolint:gosec // G306: a release asset
		return err
	}
	entries := []entry{{name: "platypus/compose/secrets/"}}
	for _, name := range []string{"compose/docker-compose.yml", "compose/.env.example"} {
		data, err := withVersion(filepath.Join(deploy, name), version)
		if err != nil {
			return err
		}
		entries = append(entries, entry{"platypus/" + name, data})
	}
	for _, dir := range []string{"compose/postgres.yml", "compose/config", "grafana"} {
		err := filepath.WalkDir(filepath.Join(deploy, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path) //nolint:gosec // G304: a file of the repository
			if err != nil {
				return err
			}
			name, err := filepath.Rel(deploy, path)
			entries = append(entries, entry{"platypus/" + filepath.ToSlash(name), data})
			return err
		})
		if err != nil {
			return err
		}
	}
	return writeArchive(filepath.Join(out, composeArchive), entries, at)
}

var versionSetting = regexp.MustCompile(`(PLATYPUS_VERSION(?::-|=))v[\w.-]+`)

// withVersion reads a file and puts version where it names the image to run.
func withVersion(path, version string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: a file of the repository
	if err != nil {
		return nil, err
	}
	if !versionSetting.Match(data) {
		return nil, fmt.Errorf("%s names no PLATYPUS_VERSION", path)
	}
	return versionSetting.ReplaceAll(data, []byte("${1}"+version)), nil
}

// repack writes a .tgz again as writeArchive does: helm package gives its files
// the time of the packaging or of the checkout.
func repack(path string, at time.Time) error {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the packaged chart
	if err != nil {
		return err
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	var entries []entry
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return writeArchive(path, entries, at)
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("%s: %s is no plain file", path, h.Name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		entries = append(entries, entry{h.Name, data})
	}
}

// writeArchive writes a .tar.gz that depends on the entries and the time only.
func writeArchive(path string, entries []entry, at time.Time) error {
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		h := &tar.Header{Typeflag: tar.TypeReg, Name: e.name, Size: int64(len(e.data)), Mode: 0o644, ModTime: at.UTC()}
		if strings.HasSuffix(e.name, "/") {
			h.Typeflag, h.Mode = tar.TypeDir, 0o700 // the folder of the secrets
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(e.data); err != nil {
			return err
		}
	}
	if err := errors.Join(tw.Close(), zw.Close()); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644) //nolint:gosec // G306: a release asset
}
