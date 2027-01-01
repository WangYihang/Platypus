package sshconfig

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// others are the sections of the file without the one with this title, and the
// names that lead elsewhere.
func (f File) others(title string) (sections []string, taken map[string]Use, err error) {
	file := filepath.Join(f.Dir, f.Name)
	text, err := os.ReadFile(file) //nolint:gosec // G304: in the user's own folder
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	for i, s := range strings.Split("\n"+string(text), "\n"+f.Mark) {
		if own, _, _ := strings.Cut(s, "\n"); i > 0 && own != title {
			sections = append(sections, "\n"+f.Mark+strings.TrimRight(s, "\n")+"\n")
		}
	}
	if taken, err = namesIn(f.Dir, filepath.Join(f.Dir, "config"), file, 0); err != nil {
		return nil, nil, err
	}
	for _, s := range sections {
		for name := range namesAfterHost(strings.NewReader(s)) {
			taken[name] = BySection
		}
	}
	return sections, taken, nil
}

// maxIncludes is how deep OpenSSH follows Include.
const maxIncludes = 16

// namesIn are the names of hosts in the user's own configuration, with what is
// included, but not from the file own.
func namesIn(dir, file, own string, depth int) (map[string]Use, error) {
	names := map[string]Use{}
	text, err := os.ReadFile(file) //nolint:gosec // G304: in the user's own configuration
	if file == own || errors.Is(err, fs.ErrNotExist) {
		return names, nil
	}
	if err != nil {
		return nil, err
	}
	for name := range namesAfterHost(bytes.NewReader(text)) {
		names[name] = ByUser
	}
	if depth == maxIncludes {
		return names, nil
	}
	for words := range lines(bytes.NewReader(text)) {
		if words[0] != "include" {
			continue
		}
		for _, f := range includedFiles(dir, words[1:]) {
			more, err := namesIn(dir, f, own, depth+1)
			if err != nil {
				return nil, err
			}
			maps.Copy(names, more)
		}
	}
	return names, nil
}

// includedFiles are the files that the patterns after Include name.
func includedFiles(dir string, patterns []string) (files []string) {
	for _, pattern := range patterns {
		if rest, ok := strings.CutPrefix(pattern, "~/"); ok {
			pattern = filepath.Join(filepath.Dir(dir), rest)
		} else if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(dir, pattern)
		}
		found, _ := filepath.Glob(pattern) // ssh takes a bad pattern as no file
		files = append(files, found...)
	}
	return files
}

// namesAfterHost yields the names after Host, without patterns.
func namesAfterHost(text io.Reader) iter.Seq[string] {
	return func(yield func(string) bool) {
		for words := range lines(text) {
			if words[0] != "host" {
				continue
			}
			for _, name := range words[1:] {
				if !strings.ContainsAny(name, "*?!") && !yield(name) {
					return
				}
			}
		}
	}
}

// lines yields the lines of an SSH configuration in words, the first in
// small letters.
func lines(text io.Reader) iter.Seq[[]string] {
	return func(yield func([]string) bool) {
		in := bufio.NewScanner(text)
		in.Buffer(nil, 1<<20) // we write one line with all names
		for in.Scan() {
			line := strings.TrimSpace(strings.ReplaceAll(in.Text(), `"`, " "))
			keyword, rest, _ := strings.Cut(strings.Replace(line, "=", " ", 1), " ")
			words := append([]string{strings.ToLower(strings.TrimSpace(keyword))}, strings.Fields(rest)...)
			if words[0] != "" && !strings.HasPrefix(words[0], "#") && !yield(words) {
				return
			}
		}
	}
}
