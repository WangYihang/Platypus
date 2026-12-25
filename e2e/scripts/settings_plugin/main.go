// Command settings_plugin writes the four files of a signed plugin that takes
// settings with a secret, and prints the id of the key it made for it. Its
// "show" returns the settings that it has.
//
//	go run ./e2e/scripts/settings_plugin <dir>
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
)

const manifest = `api_version: 1
id: com.example.mailer
name: Mail Reports
version: 1.0.0
author: { name: Example, email: plugins@example.com }
license: Apache-2.0
runtime: { type: wasm, entry: mailer.wasm, abi: extism/1 }
rpc:
  - { name: show, request: { proto: Empty }, response: { proto: Empty } }
capabilities:
  net.http: { hosts: ["mail.example.com"] }
resources: { max_memory_mb: 16, max_invocation_ms: 5000 }
config:
  schema_version: 1
  schema:
    type: object
    required: [server]
    additionalProperties: false
    properties:
      server: { type: string, description: "Mail server" }
      port: { type: integer, minimum: 1, maximum: 65535, description: "Port" }
      password: { type: string, minLength: 8, description: "Password" }
  secret_fields: [/password]
signature: { algo: minisign-ed25519, key_id: %s, sig_file: mailer.wasm.minisig }
`

func main() {
	if err := write(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func write(dir string) error {
	key, pub, err := pluginbundle.GenerateKeyPair()
	if err != nil {
		return err
	}
	id := pluginbundle.HumanKeyID(pub)
	yaml, wasm := fmt.Appendf(nil, manifest, id), wasmtest.SettingsReader()
	sig, err := pluginbundle.SignPackage(key, yaml, wasm)
	if err != nil {
		return err
	}
	for name, content := range map[string][]byte{
		"plugin.yaml": yaml, "mailer.wasm": wasm, "mailer.wasm.minisig": sig,
		"mailer.pub": []byte(pluginbundle.EncodePublicKey(pub, "")),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			return err
		}
	}
	fmt.Print(id)
	return nil
}
