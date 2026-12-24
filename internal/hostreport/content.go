package hostreport

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/operations"
)

// writer turns a report into blocks in a language.
type writer struct {
	Language
	r *operations.HostReport
}

func newDocument(r *operations.HostReport, l Language) *document {
	return writer{l, r}.document()
}

func (w writer) document() *document {
	l, r := w.Language, w.r
	d := &document{
		Language: l, Kind: l.t("Host report"), Title: cmp.Or(r.Host.Hostname, r.Host.ID),
		Head: w.head(), ContentsTitle: l.t("Contents"), Contents: w.contents(), Made: time.Unix(r.GeneratedAtUnix, 0),
		AppendixTitle: l.t("Appendix: lists"),
	}
	d.Footer = l.t("%s: %s, %s UTC", d.Kind, d.Title, formatTime(r.GeneratedAtUnix))
	for i := range r.Sections {
		if sec := &r.Sections[i]; sec.State == operations.ReportIncluded {
			s := section{ID: sec.Section, Title: l.sectionTitle(sec), Blocks: w.section(sec)}
			if inAppendix(sec) {
				d.Appendix = append(d.Appendix, s)
			} else {
				d.Sections = append(d.Sections, s)
			}
		}
	}
	return d
}

// inAppendix is for long lists that say little by themselves, so that what
// needs attention comes first.
func inAppendix(sec *operations.ReportSection) bool {
	return slices.Contains([]string{"autostart", "environment", "history", "processes", "services", "packages"}, sec.Section)
}

func (w writer) head() []block {
	return append([]block{para(w.presence()), para(w.origin())}, w.host()...)
}

// notKnown is what the agent says of a fact that it could not tell.
const notKnown = "unknown"

// host is what is known of the host itself.
func (w writer) host() []block {
	h := &w.r.Host
	var out []block
	if len(h.Tags) > 0 {
		tags := line{}
		for _, t := range h.Tags {
			name := t.Key
			if t.Value != "" {
				name += "=" + t.Value
			}
			tags = append(tags, span{Text: name, Style: tag}, span{Text: " "})
		}
		out = append(out, para(tags))
	}
	if h.Note != "" {
		out = append(out, block{Kind: note, Line: text(h.Note)})
	}
	list := block{Kind: facts}
	add := func(name, value string, st style) {
		if value != "" {
			list.Rows = append(list.Rows, []cell{txt(name), one(span{Text: value, Style: st})})
		}
	}
	for _, f := range h.Facts {
		value := f.Value
		if value == notKnown {
			value = w.t(notKnown)
		}
		add(w.t(f.Name), value, plain)
	}
	add(w.t("Started"), formatTime(h.BootTimeUnix), plain)
	add(w.t("First seen"), formatTime(h.FirstSeenAtUnix), plain)
	add(w.t("Host ID"), h.ID, code)
	add(w.t("Machine ID"), h.MachineID, code)
	return append(out, list)
}

// presence says whether the host is there.
func (w writer) presence() line {
	h := &w.r.Host
	seen := ""
	if h.LastSeenAtUnix != 0 {
		seen = w.t(", last seen %s", formatTime(h.LastSeenAtUnix))
	}
	project := span{Text: w.t(". Project %s.", h.Project)}
	switch {
	case h.ArchivedAtUnix != 0 && h.ArchivedBy != "":
		return line{{Text: w.t("Archived"), Style: strong}, {Text: w.t(" on %s by %s", formatTime(h.ArchivedAtUnix), h.ArchivedBy) + seen}, project}
	case h.ArchivedAtUnix != 0:
		return line{{Text: w.t("Archived"), Style: strong}, {Text: w.t(" on %s", formatTime(h.ArchivedAtUnix)) + seen}, project}
	case h.Online:
		return line{{Text: w.t("Online")}, project}
	}
	return line{{Text: w.t("Offline"), Style: strong}, {Text: seen}, project}
}

// origin says who made the report, when and with which options.
func (w writer) origin() line {
	r := w.r
	made := w.t("Made %s from what the server had stored.", formatTime(r.GeneratedAtUnix))
	if r.GeneratedBy != "" {
		made = w.t("Made %s by %s from what the server had stored.", formatTime(r.GeneratedAtUnix), r.GeneratedBy)
	}
	gap := w.t(" ") // between two sentences
	out := styled(made+gap, soft)
	option := func(on bool, with, without string) {
		if on {
			out = append(out, span{Text: w.t(with), Style: strong}, span{Text: gap})
		} else {
			out = append(out, span{Text: w.t(without) + gap, Style: soft})
		}
	}
	option(r.Commands, "Commands are in this report.", "Commands were left out.")
	option(r.Values, "Values of environment variables are in this report.", "Values of environment variables were left out.")
	if r.Commands || r.Values {
		out = append(out, span{Text: w.count(r.MaskedValues, "%s secret was masked, by patterns, which can miss some.", "%s secrets were masked, by patterns, which can miss some.") + gap, Style: soft})
	}
	return append(out, span{Text: w.t("All times are UTC."), Style: soft})
}

func (w writer) contents() block {
	out := block{Kind: table, Columns: []column{
		{Name: w.t("Section"), Share: 2.3}, {Name: w.t("Data from"), Share: 2.1}, {Name: w.t("Shown"), Number: true, Share: 1.3}, {Name: w.t("State"), Share: 3.8},
	}}
	appendix := [][]cell{{one(span{Text: w.t("Appendix: lists"), Style: strong}), {}, {}, {}}}
	for i := range w.r.Sections {
		sec := &w.r.Sections[i]
		name, state, shown := txt(w.sectionTitle(sec)), w.state(sec), ""
		if sec.State == operations.ReportIncluded {
			name.Link, shown = sec.Section, w.shown(sec.Section)
		} else {
			state = strings.Join(append([]string{state}, w.notes(sec)...), w.t(" "))
		}
		row := []cell{name, txt(formatTime(sec.CollectedAtUnix)), txt(shown), txt(state)}
		if inAppendix(sec) {
			appendix = append(appendix, row)
		} else {
			out.Rows = append(out.Rows, row)
		}
	}
	if len(appendix) > 1 {
		out.Rows = append(out.Rows, appendix...)
	}
	return out
}

// shown is how many rows a section in the report has, of how many when it
// is cut. Logins have no one list.
func (w writer) shown(section string) string {
	r := w.r
	switch section {
	case "findings":
		return rowCount(w, r.Findings.ReportList)
	case "alerts":
		return rowCount(w, *r.Alerts)
	case "config":
		return rowCount(w, *r.Config)
	case "ssh":
		return w.t("%s keys", rowCount(w, r.SSH.Keys))
	case "autostart":
		return rowCount(w, *r.Autostart)
	case "containers":
		return rowCount(w, r.Containers.ReportList)
	case "environment":
		return rowCount(w, *r.Environment)
	case "history":
		return w.t("%s users", rowCount(w, r.History.Users))
	case "processes":
		return rowCount(w, *r.Processes)
	case "listeners":
		return rowCount(w, r.Listeners.ReportList)
	case "services":
		return rowCount(w, r.Services.ReportList)
	case "packages":
		return rowCount(w, r.Packages.ReportList)
	}
	return ""
}

func rowCount[T any](w writer, l operations.ReportList[T]) string {
	if l.Cut() {
		return w.t("%s of %s", number(len(l.Items)), number(l.Total))
	}
	return number(len(l.Items))
}

// section is the head of a section and what it has.
func (w writer) section(sec *operations.ReportSection) []block {
	when := w.t("Data from %s, %s before this report.", formatTime(sec.CollectedAtUnix), w.age(sec.CollectedAtUnix, w.r.GeneratedAtUnix))
	if sec.Section == "alerts" {
		when = w.t("Open and acknowledged alerts when this report was made.")
	}
	out := []block{softPara(when)}
	if sec.Old || sec.Incomplete || len(sec.Notes) > 0 {
		warn := block{Kind: warning}
		if sec.Old {
			warn.Line = append(warn.Line, span{Text: w.t("Old data.") + w.t(" "), Style: strong})
		}
		if sec.Incomplete {
			warn.Line = append(warn.Line, span{Text: w.t("Incomplete."), Style: strong})
		}
		for _, n := range w.notes(sec) {
			warn.Items = append(warn.Items, text(n))
		}
		out = append(out, warn)
	}
	return append(out, w.data(sec.Section)...)
}
