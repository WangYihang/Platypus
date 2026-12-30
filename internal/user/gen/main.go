// Command gen writes the passwords that nobody may choose, for internal/user:
// scripts/task data:passwords.
package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/user"
)

func main() {
	out := flag.String("out", "", "the file to write")
	flag.Parse()
	if err := run(*out, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

// run reads lists given as SHORTEST=FILE: shorter passwords of the file are left out.
func run(out string, lists []string) error {
	var all []string
	for _, l := range lists {
		n, file, _ := strings.Cut(l, "=")
		shortest, err := strconv.Atoi(n)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(file) //nolint:gosec // given by whoever runs it
		if err != nil {
			return err
		}
		all = append(all, wanted(b, shortest)...)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	var packed bytes.Buffer
	z, err := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(z, strings.Join(all, "\n")+"\n"); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	fmt.Printf("%d passwords, %d bytes\n", len(all), packed.Len())
	return os.WriteFile(out, packed.Bytes(), 0o644) //nolint:gosec // it is committed
}

func wanted(list []byte, shortest int) []string {
	var out []string
	for line := range strings.Lines(string(list)) {
		p := user.FoldPassword(strings.TrimSpace(line))
		odd := strings.ContainsFunc(p, func(r rune) bool { return !unicode.IsPrint(r) })
		if utf8.ValidString(p) && !odd && utf8.RuneCountInString(p) >= shortest && len(p) <= user.MaxPasswordBytes {
			out = append(out, p)
		}
	}
	return out
}
