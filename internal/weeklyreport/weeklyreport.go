// Package weeklyreport is the PDF of a weekly summary: the whole lists of which
// the message has the numbers and the first tasks.
package weeklyreport

import (
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/pdfbook"
	"github.com/WangYihang/Platypus/internal/translate"
)

// Severities, the worst first. They are the order of Day.Alerts.
var Severities = []string{"critical", "high", "medium", "low"}

// Report is the week of a project. Its texts are in the language of the
// reader already. The lists have the most urgent first.
type Report struct {
	Project, ServerVersion string
	From, To               time.Time
	Zone                   *time.Location
	Hosts                  int

	Disks []Disk
	// Filling are those that will be full soon and are not among Disks.
	Filling []Disk
	Updates []Updates
	Alerts  Alerts
	Offline []Offline
	NoData  []NoData
}

// Disk is one that is nearly full, or will be. WeekAgo is nil when it is not
// known. FullOn is the day around which it will be full, in UTC as midnight,
// zero without an estimate.
type Disk struct {
	Host, Path string
	Percent    int
	WeekAgo    *int
	FullOn     time.Time
}

// Updates are those of a host that are not installed.
type Updates struct {
	Host     string
	Security int
	// All of them, nil when not known.
	All       *int
	CheckedAt time.Time
}

// Alerts are those that opened in the week.
type Alerts struct {
	Opened, Active int
	// WeekBefore is how many opened in the week before, nil when not known.
	WeekBefore *int
	Days       []Day
	Rules      []Rule
	// Open are those that are not over, also of earlier weeks: the first
	// MaxRows of OpenAll.
	Open    []Alert
	OpenAll int
}

// Day counts the alerts that opened on it, by severity.
type Day struct {
	Date   time.Time
	Alerts [4]int
}

// Rule is one that opened alerts.
type Rule struct {
	Name           string
	Opened, Active int
}

// Alert is one that is not over.
type Alert struct {
	Severity, Title, Host, TakenBy string
	OpenedAt                       time.Time
}

// Offline is a host that is gone, and since when.
type Offline struct {
	Host       string
	LastSeenAt time.Time
}

// NoData is a host of which something is not known.
type NoData struct {
	Host           string
	Disks, Updates bool // what is not known
}

// Digest is what a mail with the report shows of it.
type Digest struct {
	Figures []Figure
	// Tasks are the first of what needs doing.
	Tasks []Task
	Pages int
}

// Figure is a number of the week. Severity is how much it matters, "" when it
// does not ask for attention.
type Figure struct {
	Value    int
	Label    string
	Notes    []string
	Severity string
}

// Task is something to do, and where. Severity and Alert, its title, are set
// when it is an alert.
type Task struct{ What, Host, Severity, Alert string }

// WritePDF writes the report for A4 paper.
func WritePDF(w io.Writer, r *Report, l translate.Language) (Digest, error) {
	doc := writer{l, r}
	pages, err := pdfbook.Write(w, doc.book())
	d := doc.digest()
	d.Pages = pages
	return d, err
}
