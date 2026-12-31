// api_spec completes the API description that swag writes, swagger.json and
// swagger.yaml, with what the annotations do not say: what a caller needs, from
// the rules that internal/server/access tests, an example of each request, and
// code for those that the SDKs and platypus-cli have a call for. It also gives
// types and numbers what other generators need (generators.go).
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
	if err := errors.Join(complete(&api, needs), addSamples(&api), forGenerators(&api)); err != nil {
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
			need, ok := needs[method+" "+pathParameter.ReplaceAllString(path, ":$1")]
			if !ok {
				wrong = append(wrong, fmt.Errorf("%s: internal/server/access/rules.go does not have %s %s", op.ID, method, path))
			}
			addNeed(op, need)
			for _, err := range append(mistakes(op, need, groups), addExamples(api, op)...) {
				wrong = append(wrong, fmt.Errorf("%s: %w", op.ID, err))
			}
		}
	}
	return errors.Join(wrong...)
}

// mistakes compares the annotations of an operation with the rules and the groups.
func mistakes(op *spec.Operation, need access.Need, groups map[string]bool) []error {
	var wrong []error
	if need.Nobody != (len(op.Security) == 0) {
		wrong = append(wrong, errors.New("@Security and internal/server/access/rules.go differ"))
	}
	for _, tag := range op.Tags {
		if !groups[tag] {
			wrong = append(wrong, fmt.Errorf("the group %q has no @tag.name in internal/cmd/server/main.go", tag))
		}
	}
	return wrong
}

func addExamples(api *spec.Swagger, op *spec.Operation) []error {
	webUI, _ := op.Extensions.GetBool("x-web-ui") // the reference leaves them out
	var wrong []error
	for i := range op.Parameters {
		if webUI {
			op.Parameters[i].Example = nil // Swagger 2.0 has it in a schema only
			continue
		}
		if err := addExample(api, op, &op.Parameters[i]); err != nil {
			wrong = append(wrong, err)
		}
	}
	return wrong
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
