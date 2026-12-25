package weeklyreport

import (
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/pdfbook"
	"github.com/WangYihang/Platypus/internal/translate"
)

func (w writer) col(name translate.Text, share float64) pdfbook.Column {
	return pdfbook.Column{Name: w.t(name), Share: share}
}

func (w writer) numbers(name translate.Text, share float64) pdfbook.Column {
	return pdfbook.Column{Name: w.t(name), Share: share, Number: true}
}

// table has the first rows, and says how many there are.
func table[T any](w writer, caption string, items []T, all int, cols []pdfbook.Column, row func(T) []pdfbook.Cell) []pdfbook.Block {
	out := []pdfbook.Block{{Kind: pdfbook.Table, Caption: caption, Columns: cols, Rows: pdfbook.RowsOf(items[:min(len(items), MaxRows)], row)}}
	if all > MaxRows {
		out = append(out, pdfbook.SoftPara(w.t(firstOfText, MaxRows, all)))
	}
	return out
}

func (w writer) intro(text translate.Text, args ...any) pdfbook.Block {
	return pdfbook.Para(pdfbook.Text(w.t(text, args...)))
}

func number(n *int, unknown string) pdfbook.Cell {
	if n == nil {
		return pdfbook.CellOf(pdfbook.Span{Text: unknown, Style: pdfbook.Soft})
	}
	return pdfbook.TextCell(strconv.Itoa(*n))
}

func (w writer) disks() []pdfbook.Block {
	return append([]pdfbook.Block{w.intro(disksIntro)}, w.diskTable(w.t(disksCaption), w.r.Disks)...)
}

func (w writer) filling() []pdfbook.Block {
	return append([]pdfbook.Block{w.intro(fillingIntro)}, w.diskTable(w.t(firstCaption), w.r.Filling)...)
}

func (w writer) diskTable(caption string, disks []Disk) []pdfbook.Block {
	return table(w, caption, disks, len(disks),
		[]pdfbook.Column{w.col(hostColumn, 1.6), w.col(diskColumn, 1.6), w.numbers(usedColumn, 1.9), w.numbers(changeColumn, 1.3), w.numbers(fullColumn, 1.2)},
		func(d Disk) []pdfbook.Cell {
			change := pdfbook.CellOf(pdfbook.Span{Text: w.t(notKnown), Style: pdfbook.Soft})
			if d.WeekAgo != nil {
				change = pdfbook.TextCell(w.t(unchanged))
				if by := d.Percent - *d.WeekAgo; by != 0 {
					change = pdfbook.TextCell(w.t(changePoints, by))
				}
			}
			full := pdfbook.CellOf(pdfbook.Span{Text: w.t(noEstimate), Style: pdfbook.Soft})
			if !d.FullOn.IsZero() {
				full = pdfbook.TextCell(w.date(d.FullOn))
			}
			return []pdfbook.Cell{
				pdfbook.TextCell(d.Host), pdfbook.CodeCell(d.Path),
				pdfbook.CellOf(pdfbook.Span{Text: strconv.Itoa(d.Percent) + "%", Meter: float64(d.Percent) / 100}), change, full,
			}
		})
}

func (w writer) updates() []pdfbook.Block {
	return append([]pdfbook.Block{w.intro(updatesIntro)}, table(w, w.t(updatesCount), w.r.Updates, len(w.r.Updates),
		[]pdfbook.Column{w.col(hostColumn, 2.2), w.numbers(securityWord, 1.3), w.numbers(allColumn, 1.3), w.numbers(checkedColumn, 2)},
		func(u Updates) []pdfbook.Cell {
			return []pdfbook.Cell{pdfbook.TextCell(u.Host), number(&u.Security, ""), number(u.All, w.t(notKnown)), pdfbook.TextCell(w.at(u.CheckedAt, timeFormat))}
		})...)
}

func (w writer) alerts() []pdfbook.Block {
	a := w.r.Alerts
	intro := w.t(alertsIntro, a.Opened, a.Active)
	switch {
	case a.Opened == 0:
		intro = w.t(noAlerts)
	case a.Active == 0:
		intro = w.t(alertsOver, a.Opened)
	}
	if older := a.OpenAll - a.Active; older > 0 {
		intro += w.t(spaceText) + w.t(olderAlerts, older)
	}
	return []pdfbook.Block{pdfbook.Para(pdfbook.Text(intro))}
}

func (w writer) alertParts() []pdfbook.Part {
	a := w.r.Alerts
	chart := pdfbook.Block{Kind: pdfbook.Stacks, Caption: w.t(perDayCaption)}
	for _, s := range Severities {
		chart.Chart.Parts = append(chart.Chart.Parts, w.severity(s))
	}
	for _, d := range a.Days {
		day := d.Date.In(w.r.Zone)
		chart.Chart.Groups = append(chart.Chart.Groups, pdfbook.Group{Name: w.at(d.Date, dayFormat), Below: w.t(weekdaysShort[day.Weekday()]), Values: d.Alerts[:]})
	}
	var out []pdfbook.Part
	if a.Opened > 0 {
		out = append(out, pdfbook.Part{ID: "days", Title: w.t(perDayTitle), Blocks: []pdfbook.Block{chart}}, pdfbook.Part{ID: "rules", Title: w.t(perRuleTitle), Blocks: table(w, w.t(rulesCaption), a.Rules, len(a.Rules),
			[]pdfbook.Column{w.col(ruleColumn, 4), w.numbers(openedColumn, 1), w.numbers(activeColumn, 1)},
			func(r Rule) []pdfbook.Cell {
				return []pdfbook.Cell{pdfbook.TextCell(r.Name), number(&r.Opened, ""), number(&r.Active, "")}
			})})
	}
	if len(a.Open) == 0 {
		return out
	}
	return append(out, pdfbook.Part{ID: openID, Title: w.t(openTitle), Blocks: table(w, w.t(openCaption), a.Open, a.OpenAll,
		[]pdfbook.Column{w.col(severityWord, 1.25), w.col(alertColumn, 3.3), w.col(hostColumn, 1.75), w.col(sinceColumn, 1.85), w.col(holderColumn, 1.1)},
		func(a Alert) []pdfbook.Cell {
			holder := pdfbook.TextCell(a.TakenBy)
			if a.TakenBy == "" {
				holder = pdfbook.CellOf(pdfbook.Span{Text: w.t(nobody), Style: pdfbook.Soft})
			}
			return []pdfbook.Cell{
				pdfbook.CellOf(pdfbook.Span{Text: w.severity(a.Severity), Style: pdfbook.Style("sev " + a.Severity)}),
				pdfbook.TextCell(a.Title), pdfbook.TextCell(a.Host), pdfbook.TextCell(w.at(a.OpenedAt, timeFormat)), holder,
			}
		})})
}

func (w writer) offline() []pdfbook.Block {
	return append([]pdfbook.Block{w.intro(offlineIntro)}, table(w, w.t(goneCaption), w.r.Offline, len(w.r.Offline),
		[]pdfbook.Column{w.col(hostColumn, 2), w.col(lastColumn, 2), w.numbers(forColumn, 1.4)},
		func(h Offline) []pdfbook.Cell {
			hours := int(w.r.To.Sub(h.LastSeenAt) / time.Hour)
			return []pdfbook.Cell{pdfbook.TextCell(h.Host), pdfbook.TextCell(w.at(h.LastSeenAt, timeFormat)), pdfbook.TextCell(w.t(daysHours, hours/24, hours%24))}
		})...)
}

func (w writer) noData() []pdfbook.Block {
	return append([]pdfbook.Block{w.intro(noDataIntro)}, table(w, w.t(noDataCaption), w.r.NoData, len(w.r.NoData),
		[]pdfbook.Column{w.col(hostColumn, 2), w.col(missingColumn, 3)},
		func(h NoData) []pdfbook.Cell {
			var missing []string
			if h.Disks {
				missing = append(missing, w.t(diskUsage))
			}
			if h.Updates {
				missing = append(missing, w.t(updatesWord))
			}
			return []pdfbook.Cell{pdfbook.TextCell(h.Host), pdfbook.TextCell(strings.Join(missing, w.t(betweenText)))}
		})...)
}
