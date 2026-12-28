package pluginbundle

import (
	"strings"
	"testing"
)

func TestTranslations(t *testing.T) {
	for name, tc := range map[string]struct {
		lang string
		text ManifestText
		want string // part of the error, "" when it is fine
	}{
		"both":              {"zh", ManifestText{Name: "显卡", Description: "一行\n\n又一行"}, ""},
		"only a name":       {"pt-BR", ManifestText{Name: strings.Repeat("名", 60)}, ""},
		"nothing":           {"zh", ManifestText{}, "neither name nor description"},
		"blank":             {"zh", ManifestText{Name: " "}, "zh.name is blank"},
		"long name":         {"zh", ManifestText{Name: strings.Repeat("名", 61)}, "61 characters"},
		"long description":  {"zh", ManifestText{Description: strings.Repeat("a", 4001)}, "4001 characters"},
		"name of two lines": {"zh", ManifestText{Name: "a\nb"}, "zh.name has invisible"},
		"turned direction":  {"zh", ManifestText{Description: "a\u202eb"}, "zh.description has invisible"},
		"no language":       {"Chinese!", ManifestText{Name: "a"}, "not a language code"},
	} {
		t.Run(name, func(t *testing.T) {
			translations := map[string]ManifestText{tc.lang: tc.text}
			var got []string
			for _, err := range checkTranslations(translations) {
				got = append(got, err.Error())
			}
			if tc.want == "" && got != nil || tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The own texts of a manifest: refused for signing and showing it, but not by
// Validate, which also reads what is installed.
func TestCheckTexts(t *testing.T) {
	sk, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		old, text string
		want      string // part of the error, "" when it is fine
	}{
		"accents":          {"name: Hello", `name: "Éléphant de mer"`, ""},
		"Chinese":          {"name: Hello", `name: "显卡"`, ""},
		"lines":            {"description: hi", `description: "one\r\n\ttwo"`, ""},
		"turned direction": {"name: Hello", `name: "a\u202Eb"`, "name has invisible"},
		"zero width":       {"name: Hello", `name: "a\u200Bb"`, "name has invisible"},
		"two lines":        {"name: Hello", `name: "a\nb"`, "name has invisible"},
		"path":             {"rpc:", "capabilities: { fs.read: { paths: [\"/etc/a\\u202Eb\"] } }\nrpc:", "fs.read has invisible"},
		"author":           {"author: { name: A }", `author: { name: "a\u202Eb" }`, "author has invisible"},
		"long":             {"description: hi", "description: " + strings.Repeat("a", maxDescription+1), "8001 characters"},
	} {
		t.Run(name, func(t *testing.T) {
			manifest := SetKeyID([]byte(strings.Replace(textsManifest, tc.old, tc.text, 1)), sk.PublicKey())
			if _, err := ParseManifest(manifest); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			_, sign := SignPackage(sk, manifest, []byte("w"))
			_, inspect := InspectBundle(manifest, nil)
			for _, err := range []error{sign, inspect} {
				if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
					t.Errorf("got %v, want %q", err, tc.want)
				}
			}
		})
	}
}

const textsManifest = `api_version: 1
id: com.example.hello
name: Hello
version: 1.0.0
author: { name: A }
description: hi
runtime: { type: wasm, entry: x.wasm, abi: extism/1 }
rpc: [{ name: look }]
resources: { max_memory_mb: 16, max_invocation_ms: 1000 }
signature:
  algo: minisign-ed25519
  key_id: 0000000000000000
  sig_file: x.wasm.minisig
`
