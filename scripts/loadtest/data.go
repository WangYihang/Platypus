package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What people do on a host in a day, on average over the fleet.
const (
	actionsPerDay    = 2.0
	recordingsPerDay = 0.05
	transfersPerDay  = 0.02
	alertsPerDay     = 0.02
	reportsPerDay    = 0.01
	reconnectsPerDay = 1.0 / 7
	// bulkHosts are the hosts of the bulk command that runs once a day.
	bulkHosts = 100
	// sessionDays is how long the server keeps closed sessions.
	sessionDays = 90
	reportBytes = 50_000
)

// history writes the days of a fleet that its agents did not live
// through. The agents' own collections wrote the rest.
type history struct {
	db    *storage.DB
	hosts []*storage.Host
	users []string
	now   time.Time
	days  int
	// minuteDays have a row of usage for each minute.
	minuteDays int
	log        func(format string, args ...any)
}

// write fills the tables that grow, oldest first and a month at a time,
// so rows lie in the files about as they would.
func (g *history) write(ctx context.Context) error {
	const month = 30
	for left := g.days; left > 0; left -= month {
		from, to := g.now.Add(-time.Duration(left)*day), g.now.Add(-time.Duration(max(left-month, 0))*day)
		g.log("data: %s to %s", from.Format(time.DateOnly), to.Format(time.DateOnly))
		for _, step := range []func(context.Context, time.Time, time.Time) error{g.logins, g.activity, g.perHost, g.fleetWide, g.usageHours} {
			if err := step(ctx, from, to); err != nil {
				return err
			}
		}
	}
	if err := g.usageMinutes(ctx); err != nil {
		return err
	}
	return g.once(ctx)
}

// some returns the times at which something happened on a host in a
// period, given how often it does in a day.
func some(r *rand.Rand, perDay float64, from, to time.Time) []time.Time {
	expected := perDay * float64(to.Sub(from)) / float64(day)
	n := int(expected)
	if r.Float64() < expected-float64(n) {
		n++
	}
	out := make([]time.Time, n)
	for i := range out {
		out[i] = from.Add(time.Duration(r.Int64N(int64(to.Sub(from)))))
	}
	slices.SortFunc(out, time.Time.Compare)
	return out
}

func (g *history) logins(ctx context.Context, from, to time.Time) error {
	for i, h := range g.hosts {
		var events []*storage.AuthEvent
		for d := from.Unix() / 86_400; d < to.Unix()/86_400; d++ {
			events = append(events, host(i).logins(d)...)
		}
		for part := range slices.Chunk(events, 1000) {
			if _, err := g.db.AuthEvents().Insert(ctx, h.ID, h.ProjectID, part, to.Unix()); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *history) activity(ctx context.Context, from, to time.Time) error {
	kinds := [][3]string{
		{storage.CategoryCommand, "exec", `{"command":"systemctl status app","exit_code":0,"duration_ms":41}`},
		{storage.CategoryCommand, "shell.open", `{"shell":"/bin/bash","cols":180,"rows":45}`},
		{storage.CategoryFile, "file.read", `{"path":"/etc/nginx/nginx.conf","bytes":2211}`},
		{storage.CategoryFile, "file.list", `{"path":"/srv/app/releases"}`},
	}
	var rows []*storage.Activity
	for i, h := range g.hosts {
		r := host(i).rand("activity " + from.Format(time.DateOnly))
		add := func(at time.Time, actor, who, category, action, meta string) {
			rows = append(rows, &storage.Activity{
				At: at, ProjectID: &h.ProjectID, ActorType: actor, ActorUser: who, ActorIP: fmt.Sprintf("10.0.0.%d", r.IntN(250)+1),
				ActorUA: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36", Category: category, Action: action, TargetType: "host", TargetID: h.ID,
				TargetLabel: h.Hostname, RequestID: uuid.NewString(), DurationMs: new(int64(r.IntN(400))), Meta: meta,
			})
		}
		for _, at := range some(r, actionsPerDay, from, to) {
			k := pick(r, kinds)
			add(at, storage.ActorTypeUser, pick(r, g.users), k[0], k[1], k[2])
		}
		for _, at := range some(r, reconnectsPerDay, from, to) {
			add(at, storage.ActorTypeAgent, h.AgentID, storage.CategorySession, "session.end", "")
			add(at.Add(time.Minute), storage.ActorTypeAgent, h.AgentID, storage.CategorySession, "session.start", "")
		}
	}
	slices.SortFunc(rows, func(a, b *storage.Activity) int { return a.At.Compare(b.At) })
	for _, row := range rows {
		if _, err := g.db.Activities().RecordWithin(ctx, row, 0); err != nil {
			return err
		}
	}
	return nil
}

// perHost writes recordings, transfers, reports and sessions.
func (g *history) perHost(ctx context.Context, from, to time.Time) error {
	report := g.report()
	for i, h := range g.hosts {
		r := host(i).rand("work " + from.Format(time.DateOnly))
		for _, kind := range []struct {
			perDay float64
			write  func(at time.Time) error
		}{
			{recordingsPerDay, func(at time.Time) error { return g.recording(ctx, h, r, at) }},
			{transfersPerDay, func(at time.Time) error { return g.transfer(ctx, h, r, at) }},
			{reportsPerDay, func(at time.Time) error {
				return g.db.HostReports().Create(ctx, &storage.HostReport{
					ID: uuid.NewString(), ProjectID: h.ProjectID, HostID: h.ID, CreatedAtMs: at.UnixMilli(), CreatedBy: g.users[0], CreatedByName: adminName,
					Sections: []string{"summary", "logins", "keys"}, Format: 1, Payload: report,
				})
			}},
			{reconnectsPerDay, func(at time.Time) error { return g.session(ctx, h, at) }},
		} {
			for _, at := range some(r, kind.perDay, from, to) {
				if err := kind.write(at); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (g *history) recording(ctx context.Context, h *storage.Host, r *rand.Rand, at time.Time) error {
	id := uuid.NewString()
	if err := g.db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID: id, ProjectID: h.ProjectID, HostID: h.ID, AgentID: h.AgentID, UserID: pick(r, g.users), Cols: 180, Rows: 45, Shell: "/bin/bash",
		FilePath: "recordings/" + id + ".cast", Status: storage.RecordingStatusRecording, StartedAt: at,
	}); err != nil {
		return err
	}
	return g.db.TerminalRecordings().Finish(ctx, id, storage.RecordingStatusCompleted,
		int64(r.IntN(200_000)), int64(r.IntN(900_000)), int64(r.IntN(5000)), "", at.Add(10*time.Minute))
}

func (g *history) transfer(ctx context.Context, h *storage.Host, r *rand.Rand, at time.Time) error {
	id := uuid.NewString()
	if err := g.db.FileTransfers().Create(ctx, &storage.FileTransfer{
		ID: id, ProjectID: h.ProjectID, HostID: h.ID, UserID: pick(r, g.users), Direction: "download", Kind: "file",
		PathsJSON: fmt.Sprintf(`["/var/log/app/%s.log"]`, token(r, 8)), Status: storage.TransferStatusRunning, StartedAt: at,
	}); err != nil {
		return err
	}
	return g.db.FileTransfers().Finish(ctx, id, storage.TransferStatusDone, 1<<20, 1<<20, "", at.Add(time.Second))
}

func (g *history) session(ctx context.Context, h *storage.Host, at time.Time) error {
	if g.now.Sub(at) > sessionDays*day {
		return nil
	}
	id := uuid.NewString()
	if err := g.db.Sessions().Insert(ctx, &storage.Session{
		ID: id, ProjectID: h.ProjectID, HostID: h.ID, IngressAddr: serverAddr, RemoteAddr: "10.0.0.9:51234", Version: "v2", ConnectedAt: at,
	}); err != nil {
		return err
	}
	// The repository only ends a session now.
	_, err := g.db.ExecContext(ctx, `UPDATE sessions SET disconnected_at = ? WHERE id = ?`, at.Add(6*day).UTC(), id)
	return err
}

// report is a stored host report of the usual size.
func (g *history) report() []byte {
	var lines []string
	r := host(0).rand("report")
	for size := 0; size < reportBytes; size += 80 {
		lines = append(lines, fill(r, pick(r, commands)))
	}
	raw, _ := json.Marshal(map[string]any{"commands": lines})
	return raw
}

// fleetWide writes the alerts and the daily bulk command.
func (g *history) fleetWide(ctx context.Context, from, to time.Time) error {
	project := g.hosts[0].ProjectID
	if err := g.db.Alerts().EnsureBuiltinRules(ctx, project, alerts.BuiltinRules(), from); err != nil {
		return err
	}
	kinds := []string{storage.AlertSSHKeyAdded}
	rules, _, err := g.db.Alerts().RulesPage(ctx, project, kinds, storage.PageOpts{Limit: 1})
	if err != nil || len(rules) == 0 {
		return cmp.Or(err, fmt.Errorf("no alert rule %s", kinds[0]))
	}
	r := host(0).rand("fleet " + from.Format(time.DateOnly))
	for at := from; at.Before(to); at = at.Add(day) {
		var raised []storage.AlertRaise
		for range some(r, alertsPerDay*float64(len(g.hosts)), at, at.Add(day)) {
			h := pick(r, g.hosts)
			raised = append(raised, storage.AlertRaise{
				Rule: rules[0], HostID: h.ID, Hostname: h.Hostname, Subject: uuid.NewString(), Severity: rules[0].Severity,
				Title: "New SSH key for " + pick(r, admins), Detail: "SHA256:" + token(r, 43),
			})
		}
		if err := g.db.Alerts().Apply(ctx, storage.AlertChanges{Raise: raised}, at); err != nil {
			return err
		}
		if err := g.bulk(ctx, r, at); err != nil {
			return err
		}
	}
	return g.acknowledge(ctx, project, kinds)
}

// acknowledge leaves the newest alerts open.
func (g *history) acknowledge(ctx context.Context, project string, kinds []string) error {
	f := storage.AlertFilter{ProjectID: project, Kinds: kinds, States: []string{storage.AlertOpen}, Limit: 20}
	_, after, err := g.db.Alerts().List(ctx, storage.AllHosts(), f)
	for err == nil && after != "" {
		var page []*storage.Alert
		f.Cursor, f.Limit = after, 200
		if page, _, err = g.db.Alerts().List(ctx, storage.AllHosts(), f); err != nil || len(page) == 0 {
			return err
		}
		ids := make([]string, len(page))
		for i, a := range page {
			ids[i] = a.ID
		}
		_, err = g.db.Alerts().Acknowledge(ctx, storage.AllHosts(), project, kinds, ids, g.users[0], g.now)
	}
	return err
}

func (g *history) bulk(ctx context.Context, r *rand.Rand, at time.Time) error {
	task := &storage.BulkTask{
		ID: uuid.NewString(), ProjectID: g.hosts[0].ProjectID, Kind: "exec", Title: "uptime", Request: `{"command":"uptime"}`,
		MaxConcurrency: bulkHosts, CreatedBy: g.users[0], CreatedAt: at.UnixMilli(),
	}
	hosts := make([]*storage.BulkTaskHost, min(bulkHosts, len(g.hosts)))
	first := r.IntN(len(g.hosts))
	for i := range hosts {
		h := g.hosts[(first+i)%len(g.hosts)]
		hosts[i] = &storage.BulkTaskHost{HostID: h.ID, AgentID: h.AgentID, Hostname: h.Hostname}
	}
	repo := g.db.BulkTasks()
	if err := repo.Create(ctx, task, "", hosts); err != nil {
		return err
	}
	running, err := repo.Claim(ctx, task.ID, "loadtest", nil, at, at.Add(time.Minute))
	if err != nil {
		return err
	}
	for _, h := range running {
		h.State, h.Result = storage.BulkSucceeded, `{"exit_code":0,"stdout":"`+strings.Repeat("MTA6MTI6NDQgdXAg", 8)+`","stdout_bytes":96}`
		if _, _, err := repo.Settle(ctx, h, at.Add(time.Second)); err != nil {
			return err
		}
	}
	return nil
}

// once writes what a host has one of, however old the fleet is.
func (g *history) once(ctx context.Context) error {
	g.log("data: tags and security scans")
	for i, h := range g.hosts {
		r := host(i).rand("once")
		for key, value := range map[string]string{"env": pick(r, []string{"prod", "staging", "dev"}), "role": pick(r, roles)} {
			if err := g.db.HostAnnotations().SetTag(ctx, h.ID, h.ProjectID, key, value, g.users[0], g.now.Unix()); err != nil {
				return err
			}
		}
		scan := &storage.SecurityScan{ID: uuid.NewString(), ProjectID: h.ProjectID, HostID: h.ID, StartedAtUnix: g.now.Unix(), ElapsedMs: 900, ChecksJSON: "[]"}
		findings := make([]*storage.SecurityFinding, 15)
		for n := range findings {
			findings[n] = &storage.SecurityFinding{
				ID: uuid.NewString(), ScanID: scan.ID, HostID: h.ID, ProjectID: h.ProjectID, FindingID: fmt.Sprintf("finding.%d", n), CheckID: fmt.Sprintf("check.%d", n%6),
				Category: "configuration", Severity: pick(r, []string{"low", "medium", "high"}), Title: "A setting is weaker than recommended",
				Description: "The service accepts connections from every address.", Evidence: "listen = 0.0.0.0:" + fmt.Sprint(r.IntN(60_000)),
				Remediation: "Bind the service to a private address.", ReferencesJSON: "[]", ScannedAtUnix: g.now.Unix(),
			}
		}
		if err := g.db.SecurityScans().Save(ctx, scan, findings); err != nil {
			return err
		}
	}
	return nil
}
