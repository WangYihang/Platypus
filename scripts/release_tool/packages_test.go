package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackages(t *testing.T) {
	dir := t.TempDir()
	var sums strings.Builder
	sum := func(i int) string { return fmt.Sprintf("%064x", i) }
	names := []string{
		"platypus-cli_linux_amd64", "platypus-cli_linux_arm64", "platypus-cli_darwin_amd64",
		"platypus-cli_darwin_arm64", "platypus-cli_windows_amd64.exe", "platypus-cli_windows_arm64.exe",
	}
	for i, name := range names {
		fmt.Fprintf(&sums, "%s  %s\n", sum(i), name)
	}
	checksums := filepath.Join(dir, "checksums.txt")
	if err := os.WriteFile(checksums, []byte(sums.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writePackages(checksums, "v2.1.0", dir); err != nil {
		t.Fatal(err)
	}

	formula, err := os.ReadFile(filepath.Join(dir, "platypus-cli.rb"))
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range names[:4] {
		want := fmt.Sprintf("url \"https://github.com/WangYihang/Platypus/releases/download/v2.1.0/%s\"\n      sha256 \"%s\"\n", name, sum(i))
		if !strings.Contains(string(formula), want) {
			t.Errorf("the formula lacks\n%s", want)
		}
	}
	if ruby, err := exec.LookPath("ruby"); err == nil {
		if out, err := exec.CommandContext(t.Context(), ruby, "-c", filepath.Join(dir, "platypus-cli.rb")).CombinedOutput(); err != nil { //nolint:gosec // G204: a test
			t.Errorf("%v: %s", err, out)
		}
	}

	manifest, err := os.ReadFile(filepath.Join(dir, "platypus-cli.json"))
	if err != nil {
		t.Fatal(err)
	}
	var scoop struct {
		Version      string
		Architecture map[string]struct{ URL, Hash string }
	}
	if err := json.Unmarshal(manifest, &scoop); err != nil {
		t.Fatal(err)
	}
	arm := scoop.Architecture["arm64"]
	if scoop.Version != "2.1.0" || arm.Hash != sum(5) || !strings.HasSuffix(arm.URL, "/v2.1.0/platypus-cli_windows_arm64.exe#/platypus-cli.exe") {
		t.Errorf("scoop = %+v", scoop)
	}

	if err := os.WriteFile(checksums, []byte(sum(0)+"  "+names[0]+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writePackages(checksums, "v2.1.0", dir); err == nil {
		t.Error("no error for a platform that the release lacks")
	}
}
