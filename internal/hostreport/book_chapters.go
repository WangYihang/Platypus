package hostreport

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/WangYihang/Platypus/internal/operations"
)

// What each chapter of the PDF has.

func (w *bookWriter) write(p *part) []block {
	switch p.ID {
	case placeSummary:
		return w.summary()
	case placeAttention:
		if w.names["findings"]+w.names["alerts"]+w.names["config"] == "" {
			return []block{para(w.with("No data. See %s.", w.ref(placeSources)))}
		}
		return nil
	case placeHost, placeData:
		return nil
	case placeFacts:
		return w.captioned(p.Title, append([]block{para(w.presence())}, w.known(w.host())...))
	case placeSources:
		return w.sources()
	case placeVersions:
		return w.versions()
	}
	return w.report(p)
}

// known leaves out the facts that the agent could not tell.
func (w writer) known(blocks []block) []block {
	for i := range blocks {
		if blocks[i].Kind == facts {
			blocks[i].Rows = slices.DeleteFunc(blocks[i].Rows, func(r []cell) bool {
				return len(r[1].Lines) == 1 && len(r[1].Lines[0]) == 1 && r[1].Lines[0][0].Text == w.t(notKnown)
			})
		}
	}
	return blocks
}

// report is a section of the report, with what refers to it.
func (w *bookWriter) report(p *part) []block {
	i := slices.IndexFunc(w.r.Sections, func(s operations.ReportSection) bool { return s.Section == p.ID })
	out := []block{para(w.collected(&w.r.Sections[i]))}
	if ids := w.found[p.ID]; len(ids) > 0 {
		out = append(out, para(w.with("Problems found here: %s.", w.refs(ids))))
	}
	data := w.data(p.ID)
	n := 0
	for i := range data {
		if data[i].Kind != finding {
			continue
		}
		data[i].ID, data[i].Number = problemID(p.ID, n), w.number(p.ID)+"."+strconv.Itoa(n+1)
		if about := w.about(p.ID, n); w.names[about] != "" {
			data[i].Blocks = append(data[i].Blocks, para(w.with("The data is in %s.", w.ref(about))))
		}
		n++
	}
	return append(out, w.captioned(p.Title, data)...)
}

// about is the section that a finding is about.
func (w *bookWriter) about(section string, i int) string {
	if section == "findings" {
		return sectionOf(w.r.Findings.Items[i].CheckID)
	}
	return sectionOf(w.leaks[i].category)
}

// collected says when a section's data was collected, and where to read what
// is missing.
func (w *bookWriter) collected(sec *operations.ReportSection) line {
	out := styled(w.t("Data from %s.", formatTime(sec.CollectedAtUnix)), soft)
	if sec.Section == "alerts" {
		out = styled(w.t("Open and acknowledged alerts when this report was made."), soft)
	}
	gap := span{Text: w.t(" ")}
	if sec.Old {
		out = append(out, gap, span{Text: w.t("Old data."), Style: strong})
	}
	if sec.Incomplete {
		out = append(out, gap, span{Text: w.t("Incomplete."), Style: strong})
	}
	if sec.Incomplete || len(sec.Notes) > 0 {
		out = append(append(out, gap), w.with("See %s.", w.ref(placeSources))...)
	}
	return out
}

var severities = []string{"critical", "high", "medium", "low", "info"}

// urgent is a problem in the summary.
type urgent struct{ severity, title, id string }

func (w *bookWriter) summary() []block {
	r := w.r
	out := []block{para(text(w.t("This report describes the host %s of the project %s, as the server knew it on %s UTC.", clip(r.Host.Hostname), clip(r.Host.Project), formatTime(r.GeneratedAtUnix))))}
	counts := map[string]map[string]int{}
	var all []urgent
	add := func(section, severity, title, id string) {
		if counts[section] == nil {
			counts[section] = map[string]int{}
		}
		counts[section][severity]++
		all = append(all, urgent{severity, title, id})
	}
	if w.names["findings"] != "" {
		for i := range r.Findings.Items {
			add("findings", r.Findings.Items[i].Severity, w.findingText(&r.Findings.Items[i]).title, problemID("findings", i))
		}
		c := r.Findings.Counts // also of those that a cut list lacks
		counts["findings"] = map[string]int{"critical": c.Critical, "high": c.High, "medium": c.Medium, "low": c.Low, "info": c.Info}
	}
	if w.names["alerts"] != "" {
		for _, a := range r.Alerts.Items {
			add("alerts", a.Severity, w.alertTitle(&a), "alerts")
		}
	}
	if w.names["config"] != "" {
		for i, p := range w.leaks {
			add("config", p.risk, p.title, problemID("config", i))
		}
	}
	out = append(out, w.severityTable(counts)...)
	out = append(out, w.mostUrgent(all)...)
	return append(out, w.gaps()...)
}

// severityTable is how many problems of each severity there are.
func (w *bookWriter) severityTable(counts map[string]map[string]int) []block {
	cols := []column{col(w.t("Severity"), 1)}
	var names []string
	for i := range w.r.Sections {
		sec := &w.r.Sections[i]
		if slices.Contains([]string{"findings", "alerts", "config"}, sec.Section) && w.names[sec.Section] != "" {
			names = append(names, sec.Section)
			cols = append(cols, numbers(w.sectionTitle(sec), 1.4))
		}
	}
	if len(names) == 0 {
		return []block{para(w.with("There is no data on problems. See %s.", w.ref(placeSources)))}
	}
	return []block{{Kind: table, Caption: w.t("Problems by severity"), Columns: cols, Rows: rowsOf(severities, func(s string) []cell {
		row := []cell{one(w.severity(s))}
		for _, name := range names {
			row = append(row, txt(number(counts[name][s])))
		}
		return row
	})}}
}

// mostUrgent has the first few problems, without low ones.
func (w *bookWriter) mostUrgent(all []urgent) []block {
	const most = 8
	rank := func(u urgent) int { return slices.Index(severities, u.severity) }
	all = slices.DeleteFunc(all, func(u urgent) bool { return rank(u) < 0 || rank(u) > 2 })
	slices.SortStableFunc(all, func(a, b urgent) int { return cmp.Compare(rank(a), rank(b)) })
	if len(all) == 0 {
		return nil
	}
	out := []block{{Kind: table, Caption: w.t("The most urgent problems"), Columns: []column{col(w.t("Severity"), 1), col(w.t("Problem"), 5), col(w.t("Place"), 2.6)},
		Rows: rowsOf(all[:min(most, len(all))], func(u urgent) []cell {
			return []cell{one(w.severity(u.severity)), txt(clip(u.title)), {Lines: []line{w.ref(u.id)}}}
		})}}
	if len(all) > most {
		out = append(out, para(text(w.t("%s more of these severities are in chapter 2.", number(len(all)-most)))))
	}
	return out
}

// gaps says how many sections lack data.
func (w *bookWriter) gaps() []block {
	partial, none := 0, 0
	for i := range w.r.Sections {
		switch sec := &w.r.Sections[i]; {
		case sec.State != operations.ReportIncluded:
			none++
		case sec.Incomplete || sec.Old:
			partial++
		}
	}
	if partial+none == 0 {
		return nil
	}
	return []block{para(w.with("Of %s kinds of data, %s are incomplete or old and %s are missing. See %s.",
		text(strconv.Itoa(len(w.r.Sections))), text(strconv.Itoa(partial)), text(strconv.Itoa(none)), w.ref(placeSources)))}
}

// sources says how each kind of data was collected and what it lacks.
func (w *bookWriter) sources() []block {
	t := w.contents()
	t.Caption = w.t("Kinds of data in this report")
	t.Rows = nil
	for i := range w.r.Sections {
		sec := &w.r.Sections[i]
		name, shown := txt(w.sectionTitle(sec)), ""
		if sec.State == operations.ReportIncluded {
			name, shown = cell{Lines: []line{leadsTo(text(w.names[sec.Section]+" "+w.sectionTitle(sec)), sec.Section)}}, w.shown(sec.Section)
		}
		state := txt(w.state(sec))
		for _, n := range w.notes(sec) {
			state.Add(n, soft)
		}
		t.Rows = append(t.Rows, []cell{name, txt(formatTime(sec.CollectedAtUnix)), txt(shown), state})
	}
	return []block{para(w.origin()), t}
}

// versions are those of the programs that made the data and the report.
func (w *bookWriter) versions() []block {
	unknown := w.t("Not stored in this report")
	t := block{Kind: table, Caption: w.t("Versions"), Columns: []column{col(w.t("Component"), 4.3), col(w.t("Version"), 3.9), col(w.t("Data"), 2.4)}}
	add := func(name, version string, sections ...string) {
		data := ""
		for i := range w.r.Sections {
			if sec := &w.r.Sections[i]; slices.Contains(sections, sec.Section) && w.names[sec.Section] != "" {
				if data != "" {
					data += w.t(", ")
				}
				data += w.sectionTitle(sec)
			}
		}
		t.Rows = append(t.Rows, []cell{txt(name), mono(cmp.Or(version, unknown)), txt(data)})
	}
	add(w.t("Platypus server"), w.r.ServerVersion)
	add(w.t("Platypus agent"), w.fact("Agent version"))
	add(w.t("Report format"), strconv.Itoa(w.r.SchemaVersion))
	for _, c := range w.r.Collectors {
		add(c.PluginID, c.Version, c.Sections...)
	}
	return []block{para(text(w.t("The versions of the agent and its plugins are those when this report was made. Earlier ones may have collected the data; the server does not store which."))), t}
}

func (w *bookWriter) fact(name string) string {
	for _, f := range w.r.Host.Facts {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func (w *bookWriter) cover() [][2]line {
	r := w.r
	var out [][2]line
	add := func(name, value string, st style) {
		if value != "" {
			out = append(out, [2]line{styled(w.t(name), soft), styled(value, st)})
		}
	}
	first, last := int64(0), int64(0)
	for i := range r.Sections {
		// Alerts are read when the report is made.
		if sec := &r.Sections[i]; sec.State == operations.ReportIncluded && sec.Section != "alerts" && sec.CollectedAtUnix != 0 {
			first, last = min(cmp.Or(first, sec.CollectedAtUnix), sec.CollectedAtUnix), max(last, sec.CollectedAtUnix)
		}
	}
	data := formatTime(first)
	if formatTime(last) != data {
		data = w.t("%s to %s", data, formatTime(last))
	}
	add("Project", r.Host.Project, plain)
	add("Data from", data, plain)
	add("Report made", formatTime(r.GeneratedAtUnix)+" UTC", plain)
	add("Author", r.GeneratedBy, plain)
	add("Platypus server", r.ServerVersion, plain)
	add("Platypus agent", w.fact("Agent version"), plain)
	add("Report ID", r.ID, code)
	if r.Commands {
		add("Note", w.t("Commands are in this report."), strong)
	}
	if r.Values {
		add("Note", w.t("Values of environment variables are in this report."), strong)
	}
	return out
}

// clip shortens a text of the host for the summary; the full one is in its
// section.
func clip(s string) string {
	const most = 200
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + "…"
	}
	return s
}
