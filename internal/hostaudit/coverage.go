package hostaudit

import (
	"fmt"
	"strings"
)

// Coverage is what a collection covers, part of the stored head of each
// kind that has its items in tables.
type Coverage struct {
	CollectedAtUnix int64 `json:"collected_at_unix"`
	// Warnings are what could not be read or understood.
	Warnings []Warning `json:"warnings"`
	// Incomplete: the collection did not cover everything;
	// IncompleteReasons says what is missing.
	Incomplete        bool     `json:"incomplete"`
	IncompleteReasons []string `json:"incomplete_reasons,omitempty"`
}

// Cover returns the coverage of the audit it is part of.
func (c *Coverage) Cover() *Coverage { return c }

// Missing notes that the collection does not cover something.
func (c *Coverage) Missing(reason string) {
	c.Incomplete = true
	if len(c.IncompleteReasons) < 1000 {
		c.IncompleteReasons = append(c.IncompleteReasons, OneLine(reason))
	}
}

// Notes are the collection's notes for its status, what is missing first.
func (c *Coverage) Notes() []string {
	out := append([]string{}, c.IncompleteReasons...)
	for _, w := range c.Warnings {
		out = append(out, w.String())
	}
	return out
}

// Warning is about a file or a line of it, or about another thing named
// in Path.
type Warning struct {
	Code    string `json:"code"`
	Path    string `json:"path"`
	Line    int64  `json:"line,omitempty"`
	Message string `json:"message"`
}

func (w Warning) String() string {
	return strings.TrimPrefix(At(w.Path, w.Line)+": ", ": ") + w.Message
}

// At is a place in a file; line 0 is the whole file.
func At(path string, line int64) string {
	if line > 0 {
		return fmt.Sprintf("%s:%d", path, line)
	}
	return path
}
