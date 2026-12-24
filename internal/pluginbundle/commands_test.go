package pluginbundle

import (
	"errors"
	"strings"
	"testing"
)

const commandsManifest = `api_version: 1
id: com.example.fixed
name: Fixed
version: 1.0.0
runtime: { type: wasm, entry: a.wasm, abi: extism/1, os_targets: [linux] }
rpc: [{ name: report }]
capabilities:
  commands:
    - name: sizes
      program: [/usr/bin/psql, /opt/a b/psql]
      args: ["-X", "-c", "SELECT 'a'", ""]
      user: postgres
      timeout_seconds: 8
      max_output_kb: 256
requires_features: [fixed_commands]
resources: { max_memory_mb: 8, max_invocation_ms: 1000 }
signature: { algo: minisign-ed25519, key_id: abc, sig_file: a.wasm.minisig }
`

func TestFixedCommandLine(t *testing.T) {
	m, err := ParseManifest([]byte(commandsManifest))
	if err != nil {
		t.Fatal(err)
	}
	want := `sizes, as user postgres, up to 8 s: /usr/bin/psql (or '/opt/a b/psql') -X -c "SELECT 'a'" ''`
	if s := m.CapabilityScopes(); s[1].Family != "commands" || len(s[1].Commands) != 1 || s[1].Commands[0] != want {
		t.Fatalf("scopes = %q", s)
	}
	// What looks alike must not be the same line, or an upgrade would hide it.
	two := FixedCommand{Program: []string{"/a", "/b"}}
	for _, one := range []FixedCommand{
		{Program: []string{"/a"}, Args: []string{"(or", "/b)"}},
		{Program: []string{"/a"}, Args: []string{"(or /b)"}},
		{Program: []string{"/a (or /b)"}},
		{Program: []string{"/a"}, Args: []string{`"(or" "/b)"`}},
	} {
		if one.Line() == two.Line() {
			t.Errorf("%+v has the line of two programs: %s", one, one.Line())
		}
	}
}

func TestFixedCommandsRefused(t *testing.T) {
	for change, want := range map[string]string{
		"requires_features: [fixed_commands]=>":                                      "requires_features",
		"os_targets: [linux]=>os_targets: [linux, windows]":                          "os_targets",
		"name: sizes=>name: Sizes":                                                   "name=",
		"[/usr/bin/psql, /opt/a b/psql]=>[psql]":                                     "plain absolute path",
		"[/usr/bin/psql, /opt/a b/psql]=>[/usr/bin/../../tmp/psql]":                  "plain absolute path",
		"[/usr/bin/psql, /opt/a b/psql]=>[]":                                         "program is required",
		`"SELECT 'a'"=>"SELECT\u202e"`:                                               "printable ASCII",
		`"SELECT 'a'"=>"SELECT\n1"`:                                                  "printable ASCII",
		"user: postgres=>user: '0'":                                                  "system user",
		"timeout_seconds: 8=>timeout_seconds: 61":                                    "timeout_seconds",
		"max_output_kb: 256=>max_output_kb: 0":                                       "max_output_kb",
		"commands:\n    - name: sizes\n=>commands: []\n  x:\n    - {}\n    - z: 1\n": "1 to 64",
	} {
		from, to, _ := strings.Cut(change, "=>")
		changed := strings.Replace(commandsManifest, from, to, 1)
		if changed == commandsManifest {
			t.Fatalf("%q changes nothing", change)
		}
		if _, err := ParseManifest([]byte(changed)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", change, err)
		}
	}
}

// Signed over the wasm only, the command lines could be anybody's.
func TestFixedCommandsNeedASignedManifest(t *testing.T) {
	sk, pk, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	sig, err := Sign(sk, []byte("wasm"), "com.example.fixed@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	m, err := VerifyPackage(pk, []byte(commandsManifest), []byte("wasm"), []byte(EncodeSignature(sig)))
	if m != nil || !errors.Is(err, ErrCommandsNotSigned) || errors.Is(err, ErrManifestNotSigned) || PackageErrorCode(err) != "manifest_not_signed" {
		t.Fatalf("m = %v, err = %v", m, err)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"-X": "-X", "": "''", "a b": "'a b'", "it's": `"it's"`, `$x`: `'$x'`,
		`'$x`: `''\''$x'`, `'"`: `''\''"'`, `'\`: `''\''\'`, "'`": "''\\''`'",
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}
