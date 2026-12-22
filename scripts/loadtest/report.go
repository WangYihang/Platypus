package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// result is one run, as it is kept to compare with later ones.
type result struct {
	Started  time.Time `json:"started"`
	Commit   string    `json:"commit"`
	Database string    `json:"database"`
	Hosts    int       `json:"hosts"`
	People   int       `json:"people"`
	Days     int       `json:"days"`
	Machine  string    `json:"machine"`
	Metrics  []metric  `json:"metrics"`
	Notes    []string  `json:"notes,omitempty"`
}

// metric is one number. Lower is better for all of them. Target is 0 when
// there is none.
type metric struct {
	Name   string  `json:"name"`
	Unit   string  `json:"unit"`
	Value  float64 `json:"value"`
	Target float64 `json:"target,omitempty"`
}

func (r *result) add(name, unit string, value, target float64) {
	r.Metrics = append(r.Metrics, metric{name, unit, value, target})
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// latency adds the median and the 95th percentile of times.
func (r *result) latency(name string, times []time.Duration, median, p95 float64) {
	if len(times) == 0 {
		return
	}
	r.add(name+", median", "ms", ms(quantile(times, 0.5)), median)
	r.add(name+", p95", "ms", ms(quantile(times, 0.95)), p95)
}

// each adds every request made alone, by name.
func (r *result) each(l *latencies) {
	for _, name := range slices.Sorted(maps.Keys(l.times)) {
		if l.groups[name] != groupTerminal {
			r.latency("alone, "+l.groups[name]+": "+name, l.times[name], 0, 0)
		}
	}
}

// write prints the run as a Markdown table, beside old unless it is nil.
func (r *result) write(w io.Writer, old *result) error {
	rows := [][]string{{"", "value", "target", ""}}
	before := map[string]float64{}
	if old != nil {
		rows[0] = append(rows[0], "before", "change")
		for _, m := range old.Metrics {
			before[m.Name] = m.Value
		}
	}
	for _, m := range r.Metrics {
		row := append([]string{m.Name, number(m.Value) + " " + m.Unit}, verdict(m)...)
		if old != nil {
			row = append(row, change(m, before)...)
		}
		rows = append(rows, row)
	}
	var b strings.Builder
	title := "one agent, as released"
	if r.Database != modeAgent {
		title = fmt.Sprintf("%s, %d hosts, %d people, %s of data", r.Database, r.Hosts, r.People, period(r.Days))
	}
	fmt.Fprintf(&b, "%s\ncommit %s, %s, %s\n\n", title, r.Commit, r.Started.Format(time.DateOnly), r.Machine)
	writeTable(&b, rows)
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "\n%s\n", n)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// verdict is the target of a value and whether it is met.
func verdict(m metric) []string {
	switch {
	case m.Target <= 0:
		return []string{"", ""}
	case m.Value > m.Target:
		return []string{number(m.Target), "over"}
	default:
		return []string{number(m.Target), "ok"}
	}
}

// change is the value before, and how much it changed.
func change(m metric, before map[string]float64) []string {
	was, ok := before[m.Name]
	switch {
	case !ok:
		return []string{"", ""}
	case was == 0:
		return []string{number(was), ""}
	default:
		return []string{number(was), fmt.Sprintf("%+.0f%%", (m.Value/was-1)*100)}
	}
}

func writeTable(b *strings.Builder, rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], len(cell), 3)
		}
	}
	rule := make([]string, len(widths))
	for i, w := range widths {
		rule[i] = strings.Repeat("-", w)
	}
	for _, row := range slices.Insert(rows, 1, rule) {
		for i, cell := range row {
			fmt.Fprintf(b, "| %-*s ", widths[i], cell)
		}
		b.WriteString("|\n")
	}
}

func period(days int) string {
	if days == yearDays {
		return "a year"
	}
	return fmt.Sprintf("%d days", days)
}

// number has three digits that count.
func number(v float64) string {
	switch {
	case v >= 100:
		return fmt.Sprintf("%.0f", v)
	case v >= 10:
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func readResult(path string) (*result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := &result{}
	if err := json.Unmarshal(raw, r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

func (r *result) save(path string) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}
