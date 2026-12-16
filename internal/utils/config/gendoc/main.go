// Command gendoc writes docs/configuration.md from the option structs.
// Run it through `go generate ./internal/utils/config` (or
// `task gen -- config`); TestReferenceDocUpToDate fails when the
// committed file is stale.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

func main() {
	out := flag.String("o", "docs/configuration.md", "output path")
	flag.Parse()
	if err := os.WriteFile(*out, []byte(config.Markdown()), 0o644); err != nil { //nolint:gosec // G306: a public doc, not a secret
		fmt.Fprintln(os.Stderr, "gendoc:", err)
		os.Exit(1)
	}
}
