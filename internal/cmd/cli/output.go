package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// show writes rows as JSON with the fields of the API, or as a table with a
// line for each. none is said to people when there are no rows.
func show[T any](rc *runContext, rows []T, none string, head []string, line func(T) []string) error {
	if rc.json {
		if rows == nil {
			rows = []T{} // [] and not null
		}
		return rc.printJSON(rows)
	}
	if len(rows) == 0 {
		rc.say("%s", none)
		return nil
	}
	lines := [][]string{head}
	for _, row := range rows {
		lines = append(lines, line(row))
	}
	return rc.printLines(lines)
}

// showFields writes one thing: v as JSON, or its fields, pairs of a name and a
// value, without those that are empty.
func showFields(rc *runContext, v any, fields [][]string) error {
	if rc.json {
		return rc.printJSON(v)
	}
	var lines [][]string
	for _, f := range fields {
		if f[1] != "" {
			lines = append(lines, []string{f[0] + ":", f[1]})
		}
	}
	return rc.printLines(lines)
}

func (rc *runContext) printJSON(v any) error {
	enc := json.NewEncoder(rc.out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// printLines puts the cells under each other. A cell may come from a host, so
// it loses what would control the terminal.
func (rc *runContext) printLines(lines [][]string) error {
	var widths []int
	for _, cells := range lines {
		for i, cell := range cells {
			cells[i] = printable(cell)
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], runewidth.StringWidth(cells[i]))
		}
	}
	var out strings.Builder
	for _, cells := range lines {
		var text strings.Builder
		for i, cell := range cells {
			text.WriteString(runewidth.FillRight(cell, widths[i]+2))
		}
		out.WriteString(strings.TrimRight(text.String(), " ") + "\n")
	}
	_, err := fmt.Fprint(rc.out, out.String())
	return err
}

// say tells the user something that is no result.
func (rc *runContext) say(format string, args ...any) {
	_, _ = fmt.Fprintln(rc.errOut, printable(fmt.Sprintf(format, args...)))
}

// confirm asks a question. Without somebody to answer it, --yes is needed.
func (rc *runContext) confirm(question string) error {
	if !rc.terminal {
		return usagef("without a terminal to answer in, add --yes: %s", question)
	}
	_, _ = fmt.Fprint(rc.errOut, printable(question)+" [y/N] ")
	answer, err := readLine(rc, rc.in)
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return &exitError{exitFailed, errors.New("nothing was done")}
	}
	return nil
}

// readLine reads one line of what the user types, or ends with ctx.
func readLine(ctx context.Context, in io.Reader) (string, error) {
	type answer struct {
		line string
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		line, err := bufio.NewReader(in).ReadString('\n')
		if errors.Is(err, io.EOF) {
			err = nil
		}
		got <- answer{strings.TrimSpace(line), err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case a := <-got:
		return a.line, a.err
	}
}

// pages are the rows of all pages of a list.
func pages[P api.Page, T any](get func(cursor string) (P, error), rows func(P) []T) ([]T, error) {
	var all []T
	for page, err := range api.Pages(get) {
		if err != nil {
			return nil, err
		}
		all = append(all, rows(page)...)
	}
	return all, nil
}

const pageSize = 200 // the most that the server gives

func when(t time.Time) string {
	if t.IsZero() || t.Unix() == 0 {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func whenText(s string) string {
	t, _ := time.Parse(time.RFC3339, s)
	return when(t)
}
