// api_types writes from docs/swagger.json the types of the web UI's API, and
// the operations and types of the Go client (sdk/go/api) and the TypeScript
// client (sdk/typescript/src/api), so that what the server says about an answer
// is said once, in Go. Run it with `task gen -- swagger`;
// the UI gives the types its own names in desktop/frontend/src/lib/api.
//
// It is a program of our own because the known generators cannot be used here
// (December 2026). For TypeScript, openapi-typescript and @hey-api/openapi-ts
// need the compiler API that TypeScript 7 no longer has, and
// swagger-typescript-api makes a field that can be null optional, which hides
// the null. For Go they write 8 to 28 times as much code; the numbers are in
// docs/design/cli-and-sdk.md.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
)

func main() {
	from := flag.String("from", "docs/swagger.json", "the API description")
	to := flag.String("to", "desktop/frontend/src/lib/api/schema.gen.ts", "the TypeScript file to write")
	goDir := flag.String("go", "sdk/go/api", "the directory for the Go files")
	tsDir := flag.String("ts", "sdk/typescript/src/api", "the directory for the TypeScript client's files")
	flag.Parse()
	if err := run(*from, *to, *goDir, *tsDir); err != nil {
		log.Fatal("api_types: ", err)
	}
}

func run(from, to, goDir, tsDir string) error {
	swagger, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	d, err := parse(swagger)
	if err != nil {
		return err
	}
	files, err := golang(d)
	if err != nil {
		return err
	}
	operations, err := typescriptOperations(d)
	if err != nil {
		return err
	}
	written := map[string][]byte{
		to:                                   []byte(typescript(d, false)),
		filepath.Join(tsDir, "types.gen.ts"): []byte(typescript(d, true)),
		filepath.Join(tsDir, "operations.gen.ts"): []byte(operations),
	}
	for name, text := range files {
		written[filepath.Join(goDir, name)] = text
	}
	for name, text := range written {
		if err := os.WriteFile(name, text, 0o644); err != nil { //nolint:gosec // G306: a source file
			return err
		}
	}
	return nil
}
