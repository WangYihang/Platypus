package weeklyreport

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/WangYihang/Platypus/internal/pdfbook"
	"github.com/WangYihang/Platypus/internal/translate"
)

const (
	// maxRows is how many rows a table has.
	maxRows = 200
	// maxTasks is how many the overview names.
	maxTasks = 6
	// verySoon is how full a disk is that comes before other tasks, in percent.
	verySoon = 95
)

// IDs of the places.
const (
	overviewID = "overview"
	disksID    = "disks"
	updatesID  = "updates"
	alertsID   = "alerts"
	openID     = "open"
	offlineID  = "offline"
	noDataID   = "no-data"
)

type writer struct {
	l translate.Language
	r *Report
}

func (w writer) t(text translate.Text, args ...any) string { return text.In(w.l, args...) }

func (w writer) at(t time.Time, format translate.Text) string {
	return t.In(w.r.Zone).Format(format.In(w.l))
}

func (w writer) book() *pdfbook.Book {
	r := w.r
	from, to := w.at(r.From, dateFormat), w.at(r.To, dateFormat)
	kind := w.t(kindWord)
	b := &pdfbook.Book{
		Language: w.l, Kind: kind, Title: r.Project, Footer: w.t(footerText, kind, r.Project, from, to), Made: r.To,
		ContentsTitle: w.t(contentsWord), About: w.t(aboutText), CutHere: w.t(cutText),
	}
	for _, f := range [][2]string{
		{w.t(projectWord), r.Project}, {w.t(periodWord), w.t(periodText, from, to)}, {w.t(zoneWord), r.Zone.String()},
		{w.t(hostsWord), w.t(hostsCount, r.Hosts)}, {w.t(serverWord), r.ServerVersion},
	} {
		if f[1] != "" {
			b.Cover = append(b.Cover, [2]pdfbook.Line{pdfbook.Styled(f[0], pdfbook.Soft), pdfbook.Text(f[1])})
		}
	}
	b.Chapters = w.chapters()
	names := map[string]string{}
	for i := range b.Chapters {
		c := &b.Chapters[i]
		c.Number = strconv.Itoa(i + 1)
		names[c.ID] = w.t(chapterText, c.Number)
		for j := range c.Parts {
			c.Parts[j].Number = c.Number + "." + strconv.Itoa(j+1)
			names[c.Parts[j].ID] = w.t(sectionText, c.Parts[j].Number)
		}
	}
	b.Chapters[0].Blocks = w.overview(names)
	return b
}

// chapters has only those that have something to tell. The first is the
// overview, which refers to the others.
func (w writer) chapters() []pdfbook.Chapter {
	r := w.r
	out := []pdfbook.Chapter{{Part: pdfbook.Part{ID: overviewID, Title: w.t(overviewTitle)}, NewPage: true}}
	add := func(n int, id string, title translate.Text, blocks func() []pdfbook.Block, parts ...pdfbook.Part) {
		if n > 0 {
			out = append(out, pdfbook.Chapter{Part: pdfbook.Part{ID: id, Title: w.t(title), Blocks: blocks()}, Parts: parts, NewPage: len(out) == 1, Flows: true})
		}
	}
	add(len(r.Disks), disksID, disksTitle, w.disks)
	add(len(r.Updates), updatesID, updatesTitle, w.updates)
	add(r.Alerts.Opened, alertsID, alertsTitle, w.alerts, w.alertParts()...)
	add(len(r.Offline), offlineID, offlineTitle, w.offline)
	add(len(r.NoData), noDataID, noDataTitle, w.noData)
	return out
}

func (w writer) overview(names map[string]string) []pdfbook.Block {
	r := w.r
	out := []pdfbook.Block{
		pdfbook.Para(pdfbook.Text(w.t(introText, r.Hosts, r.Project, w.at(r.From, timeFormat), w.at(r.To, timeFormat)))),
		{Kind: pdfbook.Figures, Figures: w.figures()},
	}
	tasks := w.tasks()
	if len(tasks) == 0 {
		return append(out, pdfbook.Para(pdfbook.Text(w.t(noTasks))))
	}
	return append(out, pdfbook.Block{Kind: pdfbook.Table, Caption: w.t(firstTitle), Columns: []pdfbook.Column{
		{Share: .3}, w.col(taskColumn, 4.2), w.col(hostColumn, 1.5), w.col(placeColumn, 2.1),
	}, Rows: pdfbook.RowsOf(tasks[:min(len(tasks), maxTasks)], func(t task) []pdfbook.Cell {
		return []pdfbook.Cell{
			pdfbook.CellOf(pdfbook.Span{Text: strconv.Itoa(1 + slices.IndexFunc(tasks, func(o task) bool { return o == t })), Style: pdfbook.Strong}),
			pdfbook.TextCell(t.what), pdfbook.TextCell(t.host), {Lines: []pdfbook.Line{pdfbook.Ref(w.t(refText), names[t.place], t.place)}},
		}
	})})
}

func (w writer) figures() []pdfbook.Figure {
	r := w.r
	updates := 0
	for _, u := range r.Updates {
		updates += u.Security
	}
	figure := func(n int, label translate.Text, note string) pdfbook.Figure {
		return pdfbook.Figure{Value: strconv.Itoa(n), Label: w.t(label), Note: note}
	}
	return []pdfbook.Figure{
		figure(len(r.Disks), disksFigure, w.t(ofHosts, r.Hosts)),
		figure(len(r.Updates), updatesFigure, w.t(updatesInAll, updates)),
		figure(r.Alerts.Opened, alertsFigure, w.change()),
		figure(len(r.Offline), offlineFigure, ""),
		figure(len(r.NoData), noDataFigure, ""),
	}
}

// change compares the alerts with those of the week before.
func (w writer) change() string {
	a := w.r.Alerts
	if a.WeekBefore == nil {
		return w.t(stillOpen, a.Active)
	}
	switch d := a.Opened - *a.WeekBefore; {
	case d > 0:
		return w.t(moreAlerts, d)
	case d < 0:
		return w.t(fewerAlerts, -d)
	}
	return w.t(sameAlerts)
}

type task struct {
	rank              int
	what, host, place string
}

// tasks are what needs doing, the most urgent first.
func (w writer) tasks() []task {
	r := w.r
	var out []task
	for _, a := range r.Alerts.Open {
		if rank := slices.Index(Severities, a.Severity); rank == 0 || rank == 1 {
			out = append(out, task{rank * 2, w.t(alertTask, w.severity(a.Severity), a.Title), a.Host, openID})
		}
	}
	for _, d := range r.Disks {
		rank := 1
		if d.Percent < verySoon {
			rank = 4
		}
		out = append(out, task{rank, w.t(diskTask, d.Path, d.Percent), d.Host, disksID})
	}
	for _, h := range r.Offline {
		out = append(out, task{3, w.t(offlineTask, w.at(h.LastSeenAt, timeFormat)), h.Host, offlineID})
	}
	for _, u := range r.Updates {
		out = append(out, task{5, w.t(updatesTask, u.Security), u.Host, updatesID})
	}
	slices.SortStableFunc(out, func(a, b task) int { return cmp.Compare(a.rank, b.rank) })
	return out
}

func (w writer) severity(id string) string { return w.l.Word("severity", id, id) }
