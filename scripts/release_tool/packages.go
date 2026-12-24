package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

const (
	repository = "https://github.com/WangYihang/Platypus"
	cliName    = "platypus-cli"
	cliDesc    = "Command line of the Platypus server for managing hosts"
)

// writePackages writes what Homebrew and Scoop need to install platypus-cli:
// platypus-cli.rb and platypus-cli.json, with the sha256 of the release.
func writePackages(checksums, version, out string) error {
	sums, err := readChecksums(checksums)
	if err != nil {
		return err
	}
	p := packages{Version: strings.TrimPrefix(version, "v"), sums: sums}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	formula, err := os.Create(filepath.Join(out, cliName+".rb"))
	if err != nil {
		return err
	}
	if err := formulaText.Execute(formula, p); err != nil {
		_ = formula.Close()
		return err
	}
	if err := formula.Close(); err != nil {
		return err
	}
	manifest, err := p.scoop()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, cliName+".json"), manifest, 0o644)
}

type packages struct {
	Version string
	sums    map[string]string
}

// asset is the address and the sha256 of the program for a platform.
type asset struct{ URL, SHA256 string }

func (p packages) Asset(goos, arch string) (asset, error) {
	name := cliName + "_" + goos + "_" + arch
	if goos == "windows" {
		name += ".exe"
	}
	sum := p.sums[name]
	if sum == "" {
		return asset{}, fmt.Errorf("%s is not in the checksums", name)
	}
	return asset{fmt.Sprintf("%s/releases/download/v%s/%s", repository, p.Version, name), sum}, nil
}

var formulaText = template.Must(template.New("formula").Parse(`# Written by scripts/release_tool of Platypus; the next release replaces it.
class PlatypusCli < Formula
  desc "` + cliDesc + `"
  homepage "` + repository + `"
  version "{{.Version}}"
  license "Apache-2.0"
{{range $os, $goos := .Systems}}
  on_{{$os}} do
{{- range $cpu, $arch := $.CPUs}}
    on_{{$cpu}} do
{{- with $.Asset $goos $arch}}
      url "{{.URL}}"
      sha256 "{{.SHA256}}"
{{- end}}
    end
{{- end}}
  end
{{end}}
  def install
    bin.install Dir["platypus-cli_*"].first => "platypus-cli"
    generate_completions_from_executable(bin/"platypus-cli", "completion")
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/platypus-cli --version")
  end
end
`))

// Systems and CPUs are the names of Homebrew with those of Go.
func (packages) Systems() map[string]string {
	return map[string]string{"macos": "darwin", "linux": "linux"}
}

func (packages) CPUs() map[string]string {
	return map[string]string{"arm": "arm64", "intel": "amd64"}
}

func (p packages) scoop() ([]byte, error) {
	type download struct {
		URL  string `json:"url"`
		Hash string `json:"hash"`
	}
	architecture := map[string]download{}
	for name, arch := range map[string]string{"64bit": "amd64", "arm64": "arm64"} {
		a, err := p.Asset("windows", arch)
		if err != nil {
			return nil, err
		}
		// Scoop saves the file under the name after "#/".
		architecture[name] = download{a.URL + "#/" + cliName + ".exe", a.SHA256}
	}
	b, err := json.MarshalIndent(struct {
		Version      string              `json:"version"`
		Description  string              `json:"description"`
		Homepage     string              `json:"homepage"`
		License      string              `json:"license"`
		Architecture map[string]download `json:"architecture"`
		Bin          string              `json:"bin"`
	}{p.Version, cliDesc, repository, "Apache-2.0", architecture, cliName + ".exe"}, "", "    ")
	return append(b, '\n'), err
}

// readChecksums reads lines of "<sha256>  <name>".
func readChecksums(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sums := map[string]string{}
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		if sum, name, ok := strings.Cut(lines.Text(), "  "); ok {
			sums[name] = sum
		}
	}
	return sums, lines.Err()
}
