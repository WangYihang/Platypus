package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var archiveTime = time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)

// unpack returns the files of an archive, and fails when the time or the owner
// of one is not the fixed one.
func unpack(t *testing.T, path string) (names []string, files map[string]string) {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(mustRead(t, path)))
	if err != nil {
		t.Fatal(err)
	}
	files = map[string]string{}
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names, files
		}
		if err != nil {
			t.Fatal(err)
		}
		if !h.ModTime.Equal(archiveTime) || h.Uid != 0 || h.Gid != 0 || h.Uname != "" {
			t.Errorf("%s: %v, owner %d:%d %q", h.Name, h.ModTime, h.Uid, h.Gid, h.Uname)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		names, files[h.Name] = append(names, h.Name), string(data)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: a test
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWriteCompose(t *testing.T) {
	dir, again := t.TempDir(), t.TempDir()
	for _, out := range []string{dir, again} {
		if err := writeCompose("../../deploy", "v9.8.7-rc.1", out, archiveTime); err != nil {
			t.Fatal(err)
		}
	}
	quick := string(mustRead(t, filepath.Join(dir, "compose.yaml")))
	if want := "image: ghcr.io/wangyihang/platypus-server:${PLATYPUS_VERSION:-v9.8.7-rc.1}\n"; !strings.Contains(quick, want) {
		t.Errorf("compose.yaml lacks %q", want)
	}
	archive := filepath.Join(dir, composeArchive)
	names, files := unpack(t, archive)
	want := []string{
		"platypus/compose/.env.example",
		"platypus/compose/config/Caddyfile",
		"platypus/compose/config/loki.yaml",
		"platypus/compose/config/postgres.sh",
		"platypus/compose/config/prometheus.yml",
		"platypus/compose/config/tempo.yaml",
		"platypus/compose/docker-compose.yml",
		"platypus/compose/postgres.yml",
		"platypus/compose/secrets/",
		"platypus/grafana/dashboards/platypus-fleet.json",
		"platypus/grafana/dashboards/platypus-server.json",
		"platypus/grafana/provisioning/dashboards/platypus.yaml",
		"platypus/grafana/provisioning/datasources/platypus.yaml",
	}
	if !slices.Equal(names, want) {
		t.Errorf("the archive has %q", names)
	}
	for name, line := range map[string]string{
		"platypus/compose/docker-compose.yml": "platypus-server}:${PLATYPUS_VERSION:-v9.8.7-rc.1}\n",
		"platypus/compose/.env.example":       "\n#PLATYPUS_VERSION=v9.8.7-rc.1\n",
	} {
		if !strings.Contains(files[name], line) {
			t.Errorf("%s lacks %q", name, line)
		}
	}
	if !bytes.Equal(mustRead(t, archive), mustRead(t, filepath.Join(again, composeArchive))) {
		t.Error("a second archive differs")
	}
}

func TestRepack(t *testing.T) {
	dir := t.TempDir()
	var packed [][]byte
	for i, order := range [][]entry{
		{{"platypus/Chart.yaml", []byte("a")}, {"platypus/values.yaml", []byte("b")}},
		{{"platypus/values.yaml", []byte("b")}, {"platypus/Chart.yaml", []byte("a")}},
	} {
		path := filepath.Join(dir, "chart.tgz")
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		tw := tar.NewWriter(zw)
		for _, e := range order {
			h := &tar.Header{Name: e.name, Size: int64(len(e.data)), Mode: 0o600, Uid: 7, Uname: "me", ModTime: time.Unix(int64(i), 0)}
			if err := tw.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(e.data); err != nil {
				t.Fatal(err)
			}
		}
		if err := errors.Join(tw.Close(), zw.Close(), os.WriteFile(path, buf.Bytes(), 0o600), repack(path, archiveTime)); err != nil {
			t.Fatal(err)
		}
		if _, files := unpack(t, path); len(files) != 2 || files["platypus/Chart.yaml"] != "a" || files["platypus/values.yaml"] != "b" {
			t.Errorf("the chart has %q", files)
		}
		packed = append(packed, mustRead(t, path))
	}
	if !bytes.Equal(packed[0], packed[1]) {
		t.Error("the same files give different archives")
	}
}
