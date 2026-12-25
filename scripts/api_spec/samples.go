package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/go-openapi/spec"
)

// sample is a piece of code that does what an operation does.
type sample struct {
	Lang   string `json:"lang"`
	Source string `json:"source"`
}

// sampleFiles are programs that the tests of the SDKs and of platypus-cli run
// against a real server. The SDKs show the same operations.
var sampleFiles = []struct {
	lang, path string
	sdk        bool
}{
	{"python", "sdk/python/examples/reference.py", true},
	{"go", "sdk/go/examples/reference/main.go", true},
	{"ts", "sdk/typescript/examples/reference.ts", true},
	{"platypus-cli", "internal/cmd/cli/testdata/reference.sh", false},
}

var sampleStart = regexp.MustCompile(`^(\s*)(?:#|//) operation: (\w+)$`)

// samplesIn finds the code between "operation: name" and the next empty line,
// without the indentation of that comment.
func samplesIn(text string) map[string]string {
	found := map[string]string{}
	var name, indent string
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if m := sampleStart.FindStringSubmatch(line); m != nil {
			indent, name = m[1], m[2]
		} else if line == "" {
			name = ""
		} else if name != "" {
			found[name] = strings.TrimPrefix(found[name]+"\n"+strings.TrimPrefix(line, indent), "\n")
		}
	}
	return found
}

// addSamples gives the operations their x-samples.
func addSamples(api *spec.Swagger) error {
	byOperation, wrong, err := readSamples()
	if err != nil {
		return err
	}
	for _, item := range api.Paths.Paths {
		for _, op := range operations(item) {
			if samples := byOperation[op.ID]; samples != nil {
				op.AddExtension("x-samples", samples)
				delete(byOperation, op.ID)
			}
		}
	}
	for name, samples := range byOperation {
		wrong = append(wrong, fmt.Errorf("%s: there is no operation %s", samples[0].Lang, name))
	}
	slices.SortFunc(wrong, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(wrong...)
}

// readSamples reads the samples of each operation, and reports those that an SDK lacks.
func readSamples() (byOperation map[string][]sample, wrong []error, err error) {
	byOperation = map[string][]sample{}
	count := map[string]int{}
	for _, f := range sampleFiles {
		text, err := os.ReadFile(f.path)
		if err != nil {
			return nil, nil, err
		}
		for name, source := range samplesIn(string(text)) {
			byOperation[name] = append(byOperation[name], sample{f.lang, source})
			if f.sdk {
				count[name]++
			}
		}
	}
	for name, n := range count {
		if n != 3 {
			wrong = append(wrong, fmt.Errorf("sdk/*/examples: %s is not in all three languages", name))
		}
	}
	return byOperation, wrong, nil
}
