// api_spec completes the API description that swag writes, swagger.json and
// swagger.yaml, with what the annotations do not say: what a caller needs, from
// the rules that internal/server/access tests, an example of each request, and
// code for those that the SDKs and platypus-cli have a call for.
// Run it with `task gen -- swagger`.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"

	"github.com/go-openapi/spec"
	"sigs.k8s.io/yaml"

	"github.com/WangYihang/Platypus/internal/server/access"
)

func main() {
	dir := flag.String("dir", "docs", "the directory with swagger.json and swagger.yaml")
	flag.Parse()
	if err := run(*dir); err != nil {
		log.Fatalf("api_spec:\n%v", err)
	}
}

func run(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "swagger.json")) //nolint:gosec // G304: a file of the build
	if err != nil {
		return err
	}
	var api spec.Swagger
	if err := json.Unmarshal(raw, &api); err != nil {
		return err
	}
	needs, err := access.Routes()
	if err != nil {
		return err
	}
	if err := errors.Join(complete(&api, needs), addSamples(&api)); err != nil {
		return err
	}
	out, err := json.MarshalIndent(&api, "", "    ")
	if err != nil {
		return err
	}
	asYAML, err := yaml.JSONToYAML(out)
	if err != nil {
		return err
	}
	return errors.Join(
		os.WriteFile(filepath.Join(dir, "swagger.json"), out, 0o644),    //nolint:gosec // G306: a source file
		os.WriteFile(filepath.Join(dir, "swagger.yaml"), asYAML, 0o644), //nolint:gosec // G306: a source file
	)
}

var pathParameter = regexp.MustCompile(`\{(\w+)\}`)

// complete reports everything that is missing at once.
func complete(api *spec.Swagger, needs map[string]access.Need) error {
	var wrong []error
	groups := map[string]bool{}
	for _, tag := range api.Tags {
		groups[tag.Name] = true
	}
	for path, item := range api.Paths.Paths {
		for method, op := range operations(item) {
			say := func(format string, args ...any) {
				wrong = append(wrong, fmt.Errorf("%s: "+format, append([]any{op.ID}, args...)...))
			}
			need, ok := needs[method+" "+pathParameter.ReplaceAllString(path, ":$1")]
			if !ok {
				say("internal/server/access/rules.go does not have %s %s", method, path)
			}
			if need.Nobody != (len(op.Security) == 0) {
				say("@Security and internal/server/access/rules.go differ")
			}
			addNeed(op, need)
			for _, tag := range op.Tags {
				if !groups[tag] {
					say("the group %q has no @tag.name in internal/cmd/server/main.go", tag)
				}
			}
			if webUI, _ := op.Extensions.GetBool("x-web-ui"); webUI {
				continue // the reference leaves them out
			}
			for i := range op.Parameters {
				if err := addExample(api, op, &op.Parameters[i]); err != nil {
					say("%w", err)
				}
			}
		}
	}
	return errors.Join(wrong...)
}

func operations(item spec.PathItem) map[string]*spec.Operation {
	all := map[string]*spec.Operation{"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete, "HEAD": item.Head}
	for method, op := range all {
		if op == nil {
			delete(all, method)
		}
	}
	return all
}

func addNeed(op *spec.Operation, need access.Need) {
	if len(need.Permissions) > 0 {
		op.AddExtension("x-permissions", need.Permissions)
	}
	if need.Administrator {
		op.AddExtension("x-administrator", true)
	}
	if need.Session {
		op.AddExtension("x-session-only", true)
	}
}
