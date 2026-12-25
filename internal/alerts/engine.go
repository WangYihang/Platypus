package alerts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/changes"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	pollInterval  = 10 * time.Second
	timerInterval = time.Minute
	// settle is how long a new leader waits before it calls a host offline.
	// After an outage of the server every host looks offline until its agent
	// has reconnected, which it tries once a minute.
	settle = 5 * time.Minute
	// onlineWindow: a host seen this recently is online.
	onlineWindow = time.Minute
	// retryFailed is when a source that could not be evaluated is tried
	// again, unless it is written before.
	retryFailed = 5 * time.Minute
	// batch is how many rows one query or transaction takes on.
	batch = 500
)

// Engine evaluates the alert rules. It runs on the leader replica; two at
// once do no harm (storage.AlertsRepo.CommitSource).
type Engine struct {
	// OnChange, when set, is told after a round which projects' alerts
	// changed. Set it before Run.
	OnChange func(projectID string)
	// UsageEvery, when set, is how often the usage of hosts is recorded, 0
	// for never; else it is once a minute. Set it before Run.
	UsageEvery func() time.Duration
	// ItemKey, when set, is for recording what changed in the inventory.
	// Set it before Run.
	ItemKey changes.Key

	db     *storage.DB
	logger *slog.Logger
	now    func() time.Time
	// offlineFrom is when hosts may first be called offline.
	offlineFrom time.Time
	failed      map[storage.AlertSource]time.Time
	// looked is the last look at the disks by each disk_filling rule.
	looked map[string]diskLook
	// changed are the projects OnChange still has to hear about.
	changed map[string]bool
}

// NewEngine builds the engine.
func NewEngine(db *storage.DB, logger *slog.Logger) *Engine {
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{
		db: db, logger: logger.With(slog.String("component", "alerts")), now: time.Now,
		failed: map[storage.AlertSource]time.Time{}, changed: map[string]bool{}, looked: map[string]diskLook{},
	}
}

// Run evaluates until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	e.offlineFrom = e.now().Add(settle)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	var timer time.Time
	for {
		if now := e.now(); !now.Before(timer) {
			timer = now.Add(timerInterval)
			e.report(ctx, "timer", e.Timer(ctx))
		}
		e.report(ctx, "poll", e.Poll(ctx))
		e.report(ctx, "hosts", e.Hosts(ctx))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// report logs how a round went and passes on what it changed, also when
// it stopped halfway.
func (e *Engine) report(ctx context.Context, what string, err error) {
	for id := range e.changed {
		if e.OnChange != nil {
			e.OnChange(id)
		}
	}
	clear(e.changed)
	if err != nil && ctx.Err() == nil && !storage.SaidOnce(err) {
		e.logger.Warn("evaluation failed", slog.String("step", what), slog.String("error", err.Error()))
	}
}

// rules returns the rules that are on, by project.
func (e *Engine) rules(ctx context.Context) (map[string][]rule, error) {
	all, err := e.db.Alerts().EnabledRules(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]rule{}
	for _, r := range all {
		p, err := RuleParams(r)
		if err != nil {
			// A kind of a newer release, whose server leads again soon.
			e.logger.Warn("rule skipped", slog.String("error", err.Error()))
			continue
		}
		out[r.ProjectID] = append(out[r.ProjectID], rule{r, p})
	}
	return out, nil
}

// Poll evaluates every source that was written since its last evaluation.
func (e *Engine) Poll(ctx context.Context) error {
	var rules map[string][]rule
	var after *storage.AlertSource
	for {
		sources, err := e.db.Alerts().PendingSources(ctx, after, batch)
		if err != nil || len(sources) == 0 {
			return err
		}
		if rules == nil {
			if rules, err = e.rules(ctx); err != nil {
				return err
			}
		}
		for _, src := range sources {
			if err := ctx.Err(); err != nil {
				return err
			}
			e.source(ctx, src, rules[src.ProjectID])
		}
		after = &sources[len(sources)-1]
	}
}

// source evaluates src. A failure is logged and keeps no other source
// from its turn.
func (e *Engine) source(ctx context.Context, src storage.AlertSource, rules []rule) {
	if until, ok := e.failed[src]; ok && e.now().Before(until) {
		return
	}
	delete(e.failed, src)
	err := log.Guard("the evaluation of "+src.Source, func() error { return e.evaluate(ctx, src, rules) })
	if err == nil || errors.Is(err, storage.ErrAlertSourceMoved) || errors.Is(err, errRewritten) || ctx.Err() != nil {
		return
	}
	e.failed[src] = e.now().Add(retryFailed)
	if storage.SaidOnce(err) {
		return
	}
	e.logger.Warn("source not evaluated",
		slog.String("host_id", src.HostID), slog.String("source", src.Source), slog.String("error", err.Error()))
}

// errRewritten: the source was written while it was read. It is still
// pending and gets its turn with the next poll.
var errRewritten = errors.New("alerts: written while it was read")

// errNoData: the source has nothing to compare yet, a first collection
// that failed for example.
var errNoData = errors.New("alerts: nothing collected yet")

// input is what an evaluation starts from.
type input struct {
	host *storage.Host
	// all are the rules of the project, rules those that cover the host.
	all, rules []rule
	now        time.Time
	// first: there is no baseline yet, so nothing is new.
	first bool
}

// of are the rules of one kind.
func (in *input) of(kind string) []rule {
	var out []rule
	for _, r := range in.rules {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

// raise is an alert of r about the host and key, what it is about there.
func (in *input) raise(r rule, key, severity string, title, detail sentence.Text) storage.AlertRaise {
	return r.raise(in.host.ID, hostName(in.host), key, severity, title, detail)
}

// raise is an alert of r about a host and key, what it is about there.
func (r rule) raise(hostID, hostname, key, severity string, title, detail sentence.Text) storage.AlertRaise {
	return storage.AlertRaise{
		Rule: r.AlertRule, HostID: hostID, Hostname: hostname, Subject: subject(hostID, key), Severity: severity,
		Title: title.String(), Detail: detail.String(), Texts: storage.AlertTexts{Title: title, Detail: detail},
	}
}

// over ends the alert of r about subject.
func (r rule) over(subject string, reason sentence.Text) storage.AlertResolve {
	return storage.AlertResolve{RuleID: r.ID, Subject: subject, Reason: reason}
}

func hostName(h *storage.Host) string {
	if h.PrimaryAlias != "" {
		return h.PrimaryAlias
	}
	return h.Hostname
}

// subject names what an alert is about within its rule. It is indexed, so
// a long key, which comes from a host, is hashed.
func subject(hostID, key string) string {
	if key == "" {
		return hostID
	}
	if len(key) > 256 {
		sum := sha256.Sum256([]byte(key))
		key = "sha256:" + hex.EncodeToString(sum[:])
	}
	return hostID + " " + key
}

// input is host with the rules that count for it. The baseline moves
// whatever they are: turning one on later must not report what is old by
// then.
func (e *Engine) input(ctx context.Context, host *storage.Host, rules []rule) (*input, error) {
	in := &input{host: host, now: e.now()}
	if host.ArchivedAt != nil {
		return in, nil
	}
	var err error
	in.all = rules
	in.rules, err = e.inScope(ctx, host, rules)
	return in, err
}

func (e *Engine) evaluate(ctx context.Context, src storage.AlertSource, rules []rule) error {
	host, err := e.db.Hosts().GetByID(ctx, src.HostID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil // deleted, and its sources with it
	}
	if err != nil {
		return err
	}
	old, err := e.db.Alerts().Baseline(ctx, src)
	if err != nil {
		return err
	}
	in, err := e.input(ctx, host, rules)
	if err != nil {
		return err
	}
	var changes storage.AlertChanges
	updated, known, err := e.compare(ctx, src.Source, in, old, &changes)
	if !known {
		return nil // of a newer release
	}
	if err == nil {
		err = e.itemChanges(ctx, src, &changes)
		in.newItems(&changes)
	}
	if errors.Is(err, errNoData) {
		return e.db.Alerts().CommitSource(ctx, src, nil, storage.AlertChanges{}, in.now)
	}
	if err != nil {
		return err
	}
	baseline, err := newBaseline(updated, old)
	if err != nil {
		return err
	}
	return e.noteChange(src.ProjectID, changes, e.db.Alerts().CommitSource(ctx, src, baseline, changes, in.now))
}

// compare compares what a source has now with old, its baseline, and returns the
// new one. known is false for a source of a newer release.
func (e *Engine) compare(ctx context.Context, source string, in *input, old string, out *storage.AlertChanges) (updated any, known bool, err error) {
	switch {
	case source == storage.AlertSourceSSHAudit:
		updated, err = evaluateWith(ctx, e, in, old, out, e.sshAudit)
	case source == storage.AlertSourceSecurityScan:
		updated, err = evaluateWith(ctx, e, in, old, out, e.securityScan)
	case source == storage.AlertSourceAuthEvents:
		updated, err = evaluateWith(ctx, e, in, old, out, e.logins)
	case source == storage.AlertSourceOomKills:
		updated, err = evaluateWith(ctx, e, in, old, out, e.oomKills)
	case source == storage.AlertSourceMachine:
		updated, err = evaluateWith(ctx, e, in, old, out, e.machineChanged)
	case source == storage.AlertSourceFiles:
		updated, err = evaluateWith(ctx, e, in, old, out, e.changedFiles)
	case source == storage.InventoryKindVulnerabilities:
		updated, err = evaluateWith(ctx, e, in, old, out, e.vulnerabilities)
	case storage.IsHealthKind(source):
		updated, err = evaluateWith(ctx, e, in, old, out, e.problems(source))
	case storage.HasFindings(source):
		updated, err = evaluateWith(ctx, e, in, old, out, e.kindFindings(source))
	default:
		return nil, itemsOnly(source), nil
	}
	return updated, true, err
}

// newBaseline is what to store for updated, nil when it is old.
func newBaseline(updated any, old string) (*string, error) {
	raw, err := json.Marshal(updated)
	if s := string(raw); err == nil && s != old {
		return &s, nil
	}
	return nil, err
}

// noteChange passes err on, and without one remembers that changes were
// made.
func (e *Engine) noteChange(projectID string, changes storage.AlertChanges, err error) error {
	if err == nil && len(changes.Raise)+len(changes.Resolve) > 0 {
		e.changed[projectID] = true
	}
	return err
}

// evaluateWith reads the baseline old into a B and has fn update it. One
// that cannot be read is as good as none.
func evaluateWith[B any](ctx context.Context, e *Engine, in *input, old string, out *storage.AlertChanges,
	fn func(ctx context.Context, in *input, base *B, out *storage.AlertChanges) error,
) (*B, error) {
	base := new(B)
	if in.first = old == ""; !in.first {
		if err := json.Unmarshal([]byte(old), base); err != nil {
			e.logger.Warn("baseline unreadable, started again", slog.String("host_id", in.host.ID), slog.String("error", err.Error()))
			base, in.first = new(B), true
		}
	}
	return base, fn(ctx, in, base, out)
}

// inScope returns those of rules that cover host.
func (e *Engine) inScope(ctx context.Context, host *storage.Host, rules []rule) ([]rule, error) {
	var tags []storage.HostTag
	var out []rule
	for _, r := range rules {
		if r.Scope != (storage.AlertScope{}) {
			if tags == nil {
				var err error
				if tags, err = e.db.HostAnnotations().Tags(ctx, host.ID); err != nil {
					return nil, err
				}
			}
			if !r.Scope.Matches(tags) {
				continue
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// Timer does what no write of a source starts: the built-in rules of new
// projects, hosts that went offline or came back, usage above a limit, disks
// that fill up, memory that did not run out again, scheduled scripts, and the alerts of
// archived hosts.
func (e *Engine) Timer(ctx context.Context) error {
	repo := e.db.Alerts()
	if err := repo.EnsureBuiltinRules(ctx, "", BuiltinRules(), e.now()); err != nil {
		return err
	}
	gone, err := repo.ResolveGone(ctx, e.now())
	if err != nil {
		return err
	}
	for _, id := range gone {
		e.changed[id] = true
	}
	byProject, err := e.rules(ctx)
	if err != nil {
		return err
	}
	for _, rules := range byProject {
		for _, r := range rules {
			var err error
			switch r.Kind {
			case storage.AlertHostOffline:
				err = errors.Join(e.returned(ctx, r), e.offline(ctx, r))
			case storage.AlertHostIndirect:
				err = e.indirect(ctx, r)
			case storage.AlertUsageHigh:
				err = e.usage(ctx, r)
			case storage.AlertDiskFilling:
				err = e.filling(ctx, r, rules)
			case storage.AlertOomKill:
				err = e.oomOver(ctx, r)
			case storage.AlertScriptFailed:
				err = e.scripts(ctx, r)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// offlineUnsure reports that a host that was not seen may be connected all the
// same: the agents had no time yet to reconnect to a new leader, or the
// database did not take their heartbeats.
func (e *Engine) offlineUnsure(now time.Time) bool {
	return now.Before(e.offlineFrom) || e.db.LastSeenUnsure()
}

// returned resolves the alerts of hosts that are back.
func (e *Engine) returned(ctx context.Context, r rule) error {
	now := e.now()
	hosts, err := e.db.Alerts().ReturnedHosts(ctx, r.ID, now.Add(-time.Duration(r.OfflineMin)*time.Minute))
	for err == nil && len(hosts) > 0 {
		n := min(batch, len(hosts))
		var changes storage.AlertChanges
		for _, id := range hosts[:n] {
			changes.Resolve = append(changes.Resolve, r.over(subject(id, ""), sentence.Of("back_online", "The host is back online.")))
		}
		hosts = hosts[n:]
		err = e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, now))
	}
	return err
}

// offline is the alert about h, and the hosts behind it.
func (r rule) offline(h storage.OfflineHost, behind int) storage.AlertRaise {
	detail := sentence.Of("last_seen", "Last seen %s.", "time", utc(h.LastSeenAt))
	if behind > 0 {
		detail = detail.And(sentence.Of("offline_behind", "Hosts that reached the server through it and are offline too: %d.", "count", behind))
	}
	a := r.raise(h.ID, h.Name, "", r.Severity, sentence.Of("offline", "Host is offline"), detail)
	a.Once = true
	return a
}

// offline opens an alert for each host that went quiet after r was
// turned on.
func (e *Engine) offline(ctx context.Context, r rule) error {
	now := e.now()
	if e.offlineUnsure(now) {
		return nil
	}
	from := time.UnixMilli(r.ActiveFrom).Add(-onlineWindow)
	before := now.Add(-time.Duration(r.OfflineMin) * time.Minute)
	lost, err := lostBehind(ctx, e.db, r, now)
	if err != nil {
		return err
	}
	hosts, err := e.lostHosts(ctx, r, from, before.Add(timerInterval), lost)
	if err != nil || moreToCome(hosts, before) {
		return err
	}
	for some := range slices.Chunk(hosts, batch) {
		var changes storage.AlertChanges
		for _, h := range some {
			if h.LastSeenAt.Before(before) {
				changes.Raise = append(changes.Raise, r.offline(h, lost.count[h.ID]))
			}
		}
		if err := e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, now)); err != nil {
			return err
		}
	}
	return nil
}

// lostHosts are the hosts without an alert of r that were last seen in [from,
// before), but for those that are gone with another.
func (e *Engine) lostHosts(ctx context.Context, r rule, from, before time.Time, lost lost) ([]storage.OfflineHost, error) {
	var out []storage.OfflineHost
	for after := ""; ; {
		hosts, err := e.db.Alerts().OfflineHosts(ctx, r.AlertRule, from, before, after, batch)
		if err != nil || len(hosts) == 0 {
			return out, err
		}
		after = hosts[len(hosts)-1].ID
		for _, h := range hosts {
			if lost.with[h.ID] == "" {
				out = append(out, h)
			}
		}
	}
}

// moreToCome: some of hosts reach the limit before the next round, and none
// has waited for others as long as it may. So a site gives one message.
func moreToCome(hosts []storage.OfflineHost, limit time.Time) bool {
	more := false
	for _, h := range hosts {
		if h.LastSeenAt.Before(limit.Add(-storage.HostsTogether)) {
			return false
		}
		more = more || !h.LastSeenAt.Before(limit)
	}
	return more
}

const utcFormat = "2006-01-02 15:04 UTC"

func utc(t time.Time) string { return t.UTC().Format(utcFormat) }
