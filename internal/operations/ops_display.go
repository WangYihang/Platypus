package operations

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

// What a big screen shows of a project (docs/design/wall-display.md). It is
// written out here field by field, as visitors may see it: no addresses, ids,
// titles of alerts or people. The names of hosts leave the server only for
// somebody who is signed in and for a link that says so.

const (
	displayAlerts = 6
	displayTop    = 5
	displayHour   = time.Hour
	displaySteps  = 60 // of that hour, at most
)

// Display is a project in numbers.
type Display struct {
	Project string `json:"project"`
	// Names says that the hosts are named.
	Names bool `json:"names"`
	// AtMs is the time of the server, in Unix milliseconds.
	AtMs    int64  `json:"at_ms"`
	Version string `json:"version"`
	// Edition is absent in the open edition.
	Edition string `json:"edition,omitempty"`
	Hosts   int    `json:"hosts"`
	Online  int    `json:"online"`
	// Places have the most hosts first; Elsewhere counts the hosts without a
	// known place.
	Places    []HostPlace   `json:"places"`
	Elsewhere HostCount     `json:"elsewhere"`
	Alerts    DisplayAlerts `json:"alerts"`
	Usage     DisplayUsage  `json:"usage"`
}

// DisplayAlerts are the open alerts, counted, and the worst of them.
type DisplayAlerts struct {
	Open       int            `json:"open"`
	BySeverity map[string]int `json:"by_severity"`
	Worst      []DisplayAlert `json:"worst"`
}

// DisplayAlert is an alert without its title, which can have a path, an address
// or the name of an account.
type DisplayAlert struct {
	Severity   string `json:"severity" enums:"critical,high,medium,low,info"`
	Kind       string `json:"kind"`
	OpenedAtMs int64  `json:"opened_at_ms"`
	// What is cpu, memory or disk and Percent how much of it was used, of an
	// alert about that.
	What    string `json:"what,omitempty" enums:"cpu,memory,disk"`
	Percent int    `json:"percent,omitempty"`
	// Place is the id of the place of its host, if that is known.
	Place string `json:"place,omitempty"`
	Host  string `json:"host,omitempty"`
}

// DisplayUsage is what the hosts online use now, in percent.
type DisplayUsage struct {
	CPU    DisplayUse `json:"cpu"`
	Memory DisplayUse `json:"memory"`
	// Disk is of the fullest file system of each host.
	Disk DisplayUse `json:"disk"`
	// Hour are the averages of the last hour, the oldest first.
	Hour []DisplayAverage `json:"hour"`
}

// DisplayUse is the use of one thing. Hosts is how many reported it.
type DisplayUse struct {
	Hosts   int     `json:"hosts"`
	Average float64 `json:"average"`
	Over80  int     `json:"over_80"`
	Over90  int     `json:"over_90"`
	// Top are the hosts that use the most; empty without names.
	Top []DisplayHostUse `json:"top"`
}

// DisplayHostUse is how much a host uses.
type DisplayHostUse struct {
	Host    string  `json:"host"`
	Percent float64 `json:"percent"`
}

// DisplayAverage is the average use of the hosts at a time.
type DisplayAverage struct {
	AtMs   int64    `json:"at_ms"`
	CPU    *float64 `json:"cpu,omitempty"`
	Memory *float64 `json:"memory,omitempty"`
}

func (s *Service) registerDisplay() {
	s.ProjectDisplay = define(s, Spec{Name: "project_display", Action: authz.HostsRead, Reach: ReachFiltered}, s.projectDisplay)
}

func (s *Service) projectDisplay(ctx context.Context, c *Call, req *ProjectRequest) (*Display, error) {
	kinds, err := s.visibleAlertKinds(ctx, c)
	if err != nil {
		return nil, err
	}
	// Whoever sees the same shares the answer.
	key := strings.Join([]string{req.Project, c.visible().Key(), strings.Join(kinds, ",")}, "\n")
	return s.displays.get(ctx, key, func(ctx context.Context, last *Display) (*Display, error) {
		return s.makeDisplay(ctx, c, kinds, last)
	})
}

// makeDisplay reads everything anew, but for what of last is still true.
func (s *Service) makeDisplay(ctx context.Context, c *Call, kinds []string, last *Display) (*Display, error) {
	project, err := s.db.Projects().GetByID(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, lookupError(err, "project", "lookup project")
	}
	placed, err := s.placeHosts(ctx, c, project.ID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	places := &HostPlacesResult{}
	places.sort(placed.places)
	out := &Display{
		Project: project.Name, Names: true, AtMs: now.UnixMilli(), Version: version.Version, Edition: version.Edition,
		Hosts: len(placed.at), Online: len(placed.online), Places: places.Places, Elsewhere: places.NoAddress.plus(places.Unknown),
	}
	if out.Alerts, err = s.displayAlerts(ctx, c, kinds, placed.at); err != nil {
		return nil, err
	}
	if out.Usage, err = s.displayUsage(ctx, project.ID, c.visible(), placed.online, now, last); err != nil {
		return nil, err
	}
	return out, nil
}

// plus counts both.
func (c HostCount) plus(o HostCount) HostCount {
	c.Hosts += o.Hosts
	c.Online += o.Online
	if o.Alerts > 0 {
		c.addAlerts(storage.HostAlerts{Severity: o.WorstAlert, Open: o.Alerts})
	}
	return c
}

func (s *Service) displayAlerts(ctx context.Context, c *Call, kinds []string, at map[string]*HostPlace) (DisplayAlerts, error) {
	out := DisplayAlerts{Worst: []DisplayAlert{}}
	failed := func(err error) (DisplayAlerts, error) {
		return out, &Error{Kind: apierror.CodeInternal, Msg: "read alerts", Err: err}
	}
	var err error
	if out.BySeverity, err = s.db.Alerts().OpenBySeverity(ctx, c.visible(), c.Resource.ProjectID, kinds); err != nil {
		return failed(err)
	}
	for _, n := range out.BySeverity {
		out.Open += n
	}
	if out.Open == 0 {
		return out, nil
	}
	worst, err := s.db.Alerts().Worst(ctx, c.visible(), c.Resource.ProjectID, kinds, alerts.Severities, displayAlerts)
	if err != nil {
		return failed(err)
	}
	var ids []string
	for _, a := range worst {
		ids = append(ids, a.HostID)
	}
	names, err := s.db.Hosts().Names(ctx, ids)
	if err != nil {
		return failed(err)
	}
	for _, a := range worst {
		d := DisplayAlert{Severity: a.Severity, Kind: a.Kind, OpenedAtMs: a.OpenedAt, Host: names[a.HostID]}
		d.What, d.Percent = usedOf(a)
		if p := at[a.HostID]; p != nil && p.CountryCode != "" {
			d.Place = p.ID
		}
		out.Worst = append(out.Worst, d)
	}
	return out, nil
}

// usedOf is how much of what an alert about the use of a host is about.
func usedOf(a *storage.Alert) (what string, percent int) {
	if len(a.Texts.Title) == 0 {
		return "", 0
	}
	title := a.Texts.Title[0]
	what = map[string]string{"cpu_busy": "cpu", "memory_used": "memory", "disk_full": "disk"}[title.Code]
	percent, err := strconv.Atoi(title.Values["percent"])
	if what == "" || err != nil {
		return "", 0
	}
	return what, percent
}

func (s *Service) displayUsage(ctx context.Context, project string, reach storage.HostReach, online []string, now time.Time, last *Display) (DisplayUsage, error) {
	usage, err := s.currentUsage(ctx, online, now)
	if err != nil {
		return DisplayUsage{}, err
	}
	use := func(of func(*HostUsageNow) *float64) (DisplayUse, []hostUse) {
		var all []hostUse
		for id, u := range usage {
			if v := of(u); v != nil {
				all = append(all, hostUse{id, *v})
			}
		}
		return useOfAll(all)
	}
	var (
		out DisplayUsage
		top [3][]hostUse
		ids []string
	)
	out.CPU, top[0] = use(func(u *HostUsageNow) *float64 { return u.CPU })
	out.Memory, top[1] = use(func(u *HostUsageNow) *float64 { return u.Memory })
	out.Disk, top[2] = use(func(u *HostUsageNow) *float64 { return u.Disk })
	for _, hosts := range top {
		for _, h := range hosts {
			ids = append(ids, h.id)
		}
	}
	slices.Sort(ids)
	names, err := s.db.Hosts().Names(ctx, slices.Compact(ids))
	if err != nil {
		return DisplayUsage{}, &Error{Kind: apierror.CodeInternal, Msg: "names of hosts", Err: err}
	}
	for i, u := range []*DisplayUse{&out.CPU, &out.Memory, &out.Disk} {
		for _, h := range top[i] {
			u.Top = append(u.Top, DisplayHostUse{Host: names[h.id], Percent: h.percent})
		}
	}
	out.Hour, err = s.displayCourse(ctx, project, reach, now, last)
	return out, err
}

type hostUse struct {
	id      string
	percent float64
}

// useOfAll sums all up, and returns those that use the most.
func useOfAll(all []hostUse) (DisplayUse, []hostUse) {
	out := DisplayUse{Hosts: len(all), Top: []DisplayHostUse{}}
	sum := 0.0
	for _, h := range all {
		sum += h.percent
		if h.percent >= 80 {
			out.Over80++
		}
		if h.percent >= 90 {
			out.Over90++
		}
	}
	if len(all) > 0 {
		out.Average = sum / float64(len(all))
	}
	slices.SortFunc(all, func(a, b hostUse) int { return cmp.Or(cmp.Compare(b.percent, a.percent), cmp.Compare(a.id, b.id)) })
	return out, all[:min(len(all), displayTop)]
}

// displayCourse is the averages of the last hour, without the step that is not
// over. They stay true until the next one is.
func (s *Service) displayCourse(ctx context.Context, project string, reach storage.HostReach, now time.Time, last *Display) ([]DisplayAverage, error) {
	step := max(s.metricsEvery(), displayHour/displaySteps)
	// The rows of a step come up to a minute after its end.
	until := now.Add(-time.Minute).Truncate(step)
	if last != nil && time.UnixMilli(last.AtMs).Add(-time.Minute).Truncate(step).Equal(until) {
		return last.Usage.Hour, nil
	}
	rows, err := s.db.HostUsage().Averages(ctx, reach, projectHosts(project), step, until.Add(-displayHour), until)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load host usage", Err: err}
	}
	out := make([]DisplayAverage, 0, len(rows))
	for _, r := range rows {
		out = append(out, DisplayAverage{AtMs: r.At.UnixMilli(), CPU: r.CPU, Memory: r.Memory})
	}
	return out, nil
}

// withoutNames is d for a display that must not name the hosts.
func (d *Display) withoutNames() *Display {
	out := *d
	out.Names = false
	out.Alerts.Worst = slices.Clone(d.Alerts.Worst)
	for i := range out.Alerts.Worst {
		out.Alerts.Worst[i].Host = ""
	}
	for _, u := range []*DisplayUse{&out.Usage.CPU, &out.Usage.Memory, &out.Usage.Disk} {
		u.Top = []DisplayHostUse{}
	}
	return &out
}
