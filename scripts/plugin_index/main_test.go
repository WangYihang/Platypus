package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

const id = "io.github.anna.disk"

type fixture struct {
	*directory
	t         *testing.T
	author    pluginbundle.SecretKey
	versions  string
	withdrawn string
	said      *bytes.Buffer
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	system, author := key(t), key(t)
	f := &fixture{t: t, author: author, said: &bytes.Buffer{}}
	f.directory = &directory{
		registry: filepath.Join(root, "registry"), packages: filepath.Join(root, "packages"), index: filepath.Join(root, "data", "plugin-index.json"),
		key: system.PublicKey(), load: func() (pluginbundle.SecretKey, error) { return system, nil }, out: f.said,
		now: func() time.Time { return time.Unix(1000, 0) },
	}
	return f
}

func key(t *testing.T) pluginbundle.SecretKey {
	t.Helper()
	sk, _, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return sk
}

func (f *fixture) write(name, data string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// add makes, signs and lists a version that may read paths.
func (f *fixture) add(version string, paths ...string) {
	f.t.Helper()
	manifest := pluginbundle.SetKeyID([]byte(fmt.Sprintf(`api_version: 1
id: %s
name: "Disk\u001b[2J"
version: %s
author: { name: Anna }
translations: { zh: { name: 磁盘 } }
license: MIT
runtime: { type: wasm, entry: disk.wasm, abi: extism/1, os_targets: [linux] }
rpc: [{ name: look }]
capabilities: { fs.read: { paths: [%s] } }
resources: { max_memory_mb: 16, max_invocation_ms: 1000 }
signature:
  algo: minisign-ed25519
  key_id: 0000000000000000
  sig_file: disk.wasm.minisig
`, id, version, strings.Join(paths, ", "))), f.author.PublicKey())
	wasm := "\x00asm" + version
	sig, err := pluginbundle.SignPackage(f.author, manifest, []byte(wasm))
	if err != nil {
		f.t.Fatal(err)
	}
	dir := filepath.Join(f.packages, id, version)
	entry := "  - version: " + version + "\n"
	for what, file := range map[string][2]string{"manifest": {"plugin.yaml", string(manifest)}, "wasm": {"disk.wasm", wasm}, "signature": {"disk.wasm.minisig", string(sig)}} {
		f.write(filepath.Join(dir, file[0]), file[1])
		entry += fmt.Sprintf("    %s: { url: https://example.com/x, sha256: %x }\n", what, sha256.Sum256([]byte(file[1])))
	}
	f.versions += entry
	f.list()
}

func (f *fixture) list() {
	f.t.Helper()
	text := "id: " + id + "\ncategory: look\nrepository: https://github.com/anna/disk\npublic_key: " + pluginbundle.PublicKeyLine(f.author.PublicKey()) + "\n"
	if f.versions != "" {
		text += "versions:\n" + f.versions
	}
	if f.withdrawn != "" {
		text += "withdrawn:\n" + f.withdrawn
	}
	f.write(filepath.Join(f.registry, id+".yaml"), text)
}

// run signs with the answer and returns what was printed.
func (f *fixture) run(answer string) (string, error) {
	f.said.Reset()
	f.in = strings.NewReader(answer + "\n")
	err := f.sign()
	return f.said.String(), err
}

func (f *fixture) signs(texts ...string) {
	f.t.Helper()
	out, err := f.run("y")
	if err != nil {
		f.t.Fatal(err, out)
	}
	for _, text := range texts {
		if !strings.Contains(out, text) {
			f.t.Errorf("no %q in:\n%s", text, out)
		}
	}
}

func (f *fixture) refuses(want string) {
	f.t.Helper()
	before, _ := os.ReadFile(f.index)
	if out, err := f.run("y"); err == nil || !strings.Contains(err.Error(), want) {
		f.t.Errorf("err = %v, want %q\n%s", err, want, out)
	}
	if after, _ := os.ReadFile(f.index); !bytes.Equal(before, after) {
		f.t.Error("a refused index was written")
	}
}

func TestTheWholeWay(t *testing.T) {
	f := newFixture(t)
	f.add("1.9.0", "/proc/mounts")
	if out, err := f.run(""); err == nil || !strings.Contains(out, "NEW PLUGIN  "+id+" 1.9.0") {
		t.Fatal(err, out)
	}
	if idx, err := f.present(); idx != nil || err != nil {
		t.Fatal("signed without a yes", err)
	}
	f.signs("first index", `name        "Disk\x1b[2J" by "Anna"`, `name (zh)   "磁盘"`, `+ fs.read "/proc/mounts"`)

	idx, err := f.present()
	if err != nil {
		t.Fatal(err)
	}
	if e := idx.Plugins[0]; e.WasmURL != id+"/1.9.0/disk.wasm" || e.Repository != "https://github.com/anna/disk" || len(e.Capabilities) != 1 || e.Tags[0] != "look" {
		t.Errorf("%+v", e)
	}

	// Nothing new: nothing is signed, and the date stays.
	f.signs("nothing to sign")
	if again, _ := f.present(); again.GeneratedAt != idx.GeneratedAt {
		t.Error("signed again")
	}

	f.add("1.10.0", "/etc")
	f.signs("NEW VERSION  "+id+" 1.10.0", "compared with 1.9.0", `+ fs.read "/etc"`, `- fs.read "/proc/mounts"`)
	// The clock stood still, the serial number did not.
	if next, _ := f.present(); next.GeneratedAt != idx.GeneratedAt+1 || next.Plugins[1].LatestVersion != "1.10.0" {
		t.Errorf("%+v", next)
	}

	f.versions, f.withdrawn = "", "  - { version: 1.10.0, reason: sends data away }\n  - { version: 1.9.0, reason: the same }\n"
	f.list()
	f.signs("WITHDRAWN  "+id+` 1.10.0: "sends data away"`, "plugin versions: 0 (2 before), withdrawn: 2 (0 before)")
	f.said.Reset()
	if err := f.check(); err != nil || !strings.Contains(f.said.String(), "2 withdrawn") {
		t.Error(err, f.said)
	}

	f.withdrawn = ""
	f.add("1.11.0", "/etc")
	f.refuses("has to stay in `withdrawn`")
}

func TestRefuses(t *testing.T) {
	f := newFixture(t)
	f.add("1.0.0", "/etc")
	wasm := filepath.Join(f.packages, id, "1.0.0", "disk.wasm")

	good, _ := os.ReadFile(wasm)
	f.write(wasm, "something else")
	f.refuses("the registry says")
	if err := os.Remove(wasm); err != nil {
		t.Fatal(err)
	}
	f.refuses("run the check of the registry first")
	f.write(wasm, string(good))

	// The files are the reviewed ones, but another key is listed.
	author := f.author
	f.author = key(t)
	f.list()
	f.refuses("does not match")
	f.author = author
	f.list()

	system := f.load
	f.load = func() (pluginbundle.SecretKey, error) { return key(t), nil }
	f.refuses("not signed by Platypus")
	f.load = system
	f.signs()

	f.versions = ""
	f.add("1.0.0", "/")
	f.refuses("signed with other files before")

	f.write(f.index, "{}")
	f.refuses("not signed by Platypus")
	if err := f.check(); err == nil {
		t.Error("-check accepts a changed index")
	}
}
