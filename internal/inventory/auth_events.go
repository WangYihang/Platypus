package inventory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The login event collector. There is one for Linux; on any other
// OS it is not installed and the status says so.
const (
	AuthEventsPluginID = "com.platypus.sys-logins-linux"
	authEventsMethod   = "collect_auth_events"
)

var authEventsPlugins = map[string]string{"": AuthEventsPluginID}

const (
	// authBackfill is how far back the first collection of a host goes.
	authBackfill = 30 * 24 * time.Hour
	// authOverlap is read again each time, for records written late or
	// while the last collection ran. More than an hour, because a text
	// log's local time can be off by one when summer time ends.
	authOverlap      = 65 * time.Minute
	authPageMaxItems = 5000
	authMaxGaps      = 8
	authMaxSessions  = 500
	// What the state of a log keeps of the collector's own words. A cursor
	// is some 100 bytes for each file of the log.
	authMaxCursor   = 16 << 10
	authMaxStatuses = 200
	authMaxPath     = 4 << 10
)

// authLogGroups are the logs in the order they are read. The journal and the
// text logs go together, because the journal decides what the others are read
// for; before wtmp and btmp, which say less, so that those become the
// duplicates. share is when in the budget a log must be done, so that a flood
// in one leaves time for the rest.
var authLogGroups = []struct {
	name    string
	sources []string
	share   float64
}{
	{storage.AuthSourceUtmp, []string{storage.AuthSourceUtmp}, 0.1},
	{storage.AuthSourceLog, []string{storage.AuthSourceJournal, storage.AuthSourceAuthLog}, 0.5},
	{storage.AuthSourceWtmp, []string{storage.AuthSourceWtmp}, 0.75},
	{storage.AuthSourceBtmp, []string{storage.AuthSourceBtmp}, 0.85},
}

// authLimits bound one collection. What they leave out becomes a gap,
// which later collections fill.
type authLimits struct {
	// events of one log, newest first; reaching it ends with that page.
	events int
	pages  int
	// budget is when no further page is asked for, which leaves the last
	// one its time under Timeout.
	budget time.Duration
	// pageItems is what is asked of the collector per page.
	pageItems int
}

var defaultAuthLimits = authLimits{events: 50_000, pages: 400, budget: 75 * time.Second, pageItems: authPageMaxItems}

// authEventsPage is a page of the collector's. Its "truncated" says no
// more than Errors and the flags of the events that were cut.
type authEventsPage struct {
	Events        []*storage.AuthEvent       `json:"events"`
	NextCursor    string                     `json:"next_cursor"`
	Done          bool                       `json:"done"`
	Errors        []string                   `json:"errors"`
	SourcesStatus []storage.AuthSourceStatus `json:"sources_status"`
}

// AuthCollection is what one collection did.
type AuthCollection struct {
	// NewEvents were not stored before.
	NewEvents int
	// Warnings say what could not be read and which gaps are open.
	Warnings []string
}

type authCollector struct {
	svc    *core.AgentLinkService
	db     *storage.DB
	host   *storage.Host
	limits authLimits
	start  time.Time
	now    time.Time
	res    AuthCollection
	states map[string]*storage.AuthSourceState
	// readUntilUs: what the log has until then was read before.
	readUntilUs int64
}

// CollectAuthEvents reads what is new in a host's login records and logs
// and stores it. A log that cannot be read does not keep the others from
// being read; the first error is returned at the end.
func CollectAuthEvents(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host) (AuthCollection, error) {
	return collectAuthEvents(ctx, svc, db, host, defaultAuthLimits, time.Now())
}

func collectAuthEvents(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, limits authLimits, now time.Time,
) (AuthCollection, error) {
	if host == nil || host.AgentID == "" {
		return AuthCollection{}, ErrNoAgent
	}
	states, err := db.AuthEvents().Sources(ctx, host.ID)
	if err != nil {
		return AuthCollection{}, err
	}
	c := &authCollector{svc: svc, db: db, host: host, limits: limits, start: time.Now(), now: now.UTC(), states: states}
	var first error
	for _, g := range authLogGroups {
		if c.states[g.name] == nil {
			c.states[g.name] = &storage.AuthSourceState{Source: g.name}
		}
		err := c.collectNew(ctx, c.states[g.name], g.sources, time.Duration(g.share*float64(limits.budget)))
		if err == nil {
			continue
		}
		if Offline(err) || PluginUnavailable(err) || ctx.Err() != nil {
			return c.res, err
		}
		if first == nil {
			first = fmt.Errorf("%s: %w", strings.Join(g.sources, ", "), err)
		}
	}
	if first == nil {
		first = c.fillGaps(ctx)
	}
	c.warnStates()
	return c.res, first
}

// authPass is one run through a log, or through what a gap left of it.
type authPass struct {
	statuses []storage.AuthSourceStatus
	sessions []*storage.AuthEvent
	events   int
	// newestUs is the newest event that is not in the future: a clock
	// that was wrong for a while must not hide what comes after.
	newestUs int64
	lastUs   int64
	// cursor is where the pass got to and stopped why it did not finish.
	cursor, stopped string
	// lost: the collector no longer knows the place cursor stands for.
	lost bool
}

func (c *authCollector) read(ctx context.Context, req map[string]any, cursor string, until time.Duration) (*authPass, error) {
	p := &authPass{cursor: cursor}
	req["max_items"], req["max_bytes"] = c.limits.pageItems, pageMaxBytes
	pages := 0
	// Even a log whose share of the time is used up gets a page, because
	// without a cursor its gap could not be filled.
	budget := max(until-time.Since(c.start), time.Second).Round(time.Second)
	stopped, err := walkPages(cursor, c.limits.pages, budget, func(cursor string) (string, bool, error) {
		if p.events >= c.limits.events {
			p.stopped = fmt.Sprintf("stopped after %d events", p.events)
			return "", true, nil
		}
		req["cursor"] = cursor
		var pg authEventsPage
		if err := CallPluginJSON(ctx, c.svc, c.host.AgentID, pluginForOS(authEventsPlugins, c.host.OS), authEventsMethod, req, &pg); err != nil {
			return "", false, err
		}
		if err := c.addPage(ctx, p, &pg); err != nil {
			return "", false, err
		}
		if req[withoutFailed] != nil && slices.ContainsFunc(pg.Events, isFailedLogin) {
			p.stopped = "this version of the collector cannot leave out failed logins"
			return "", true, nil
		}
		if len(pg.NextCursor) > authMaxCursor {
			return "", false, errors.New("the collector's cursor is too long")
		}
		pages++
		if pg.NextCursor != "" {
			p.cursor = pg.NextCursor
		}
		return pg.NextCursor, pg.Done, nil
	})
	switch {
	case stopped != "":
		p.stopped = stopped
	case err != nil && pages > 0 && ctx.Err() == nil:
		// What was read is stored; go on from there next time.
		p.stopped = "stopped by an error: " + hostaudit.OneLine(err.Error())
		err = nil
	}
	return p, err
}

func (c *authCollector) addPage(ctx context.Context, p *authPass, pg *authEventsPage) error {
	p.statuses = addStatuses(p.statuses, pg.SourcesStatus)
	for _, e := range pg.Errors {
		p.lost = p.lost || strings.HasPrefix(e, "cursor: ")
	}
	c.warn(pg.Errors...)
	events := make([]*storage.AuthEvent, 0, len(pg.Events))
	for _, e := range pg.Events {
		if e == nil { // an empty entry in the answer
			continue
		}
		if e.Kind == storage.AuthKindSessionActive {
			if len(p.sessions) <= authMaxSessions { // one more says that some are missing
				e.Normalize()
				p.sessions = append(p.sessions, e)
			}
			continue
		}
		p.events++
		if !c.mayBeSummed(e) {
			events = append(events, e)
		}
		p.lastUs = e.TsUs
		if e.TsUs <= c.now.UnixMicro() {
			p.newestUs = max(p.newestUs, e.TsUs)
		}
	}
	n, err := c.db.AuthEvents().Insert(ctx, c.host.ID, c.host.ProjectID, events, c.now.Unix())
	c.res.NewEvents += n
	return err
}

// mayBeSummed tells whether e was read before and is so old that it may be in a sum
// of failed logins. It would be counted again.
func (c *authCollector) mayBeSummed(e *storage.AuthEvent) bool {
	return c.readUntilUs > 0 && e.TsUs <= min(c.readUntilUs, c.now.Add(-storage.AuthSumAge).UnixMicro())
}

func (c *authCollector) warn(notes ...string) {
	c.res.Warnings = appendNotes(c.res.Warnings, notes, storage.InventoryWarningsMax)
}

// collectNew reads what a log has since its watermark.
func (c *authCollector) collectNew(ctx context.Context, s *storage.AuthSourceState, sources []string, until time.Duration) error {
	since := c.now.Add(-authBackfill).Unix()
	if s.WatermarkUs > 0 {
		since = min(s.WatermarkUs/1_000_000, c.now.Unix()) - int64(authOverlap/time.Second)
	}
	from := map[string]int64{}
	for _, src := range sources {
		from[src] = since
	}
	if s.Source == storage.AuthSourceUtmp {
		from[storage.AuthSourceUtmp] = 0
	}
	c.readUntilUs = s.WatermarkUs
	p, err := c.read(ctx, map[string]any{"sources": sources, "since": from, "now": c.now.Unix()}, "", until)
	c.readUntilUs = 0
	if err != nil {
		return err
	}
	s.Statuses = mergeStatuses(s.Statuses, p.statuses)
	if p.stopped == "" && !slices.ContainsFunc(p.statuses, readable) {
		return c.save(ctx, s)
	}
	// Past the old watermark, a log read backwards has only what was read
	// before: records written late come first in it.
	onlyOverlap := p.events > 0 && p.lastUs < s.WatermarkUs
	s.ReadAtUnix = c.now.Unix()
	s.WatermarkUs = max(min(s.WatermarkUs, c.now.UnixMicro()), p.newestUs)
	if s.Source == storage.AuthSourceUtmp {
		s.SessionsTruncated = len(p.sessions) > authMaxSessions || p.stopped != ""
		s.Sessions = p.sessions[:min(len(p.sessions), authMaxSessions)]
		return c.save(ctx, s)
	}
	switch {
	case p.stopped == "":
		c.setComplete(s, p.statuses, since)
	case !onlyOverlap:
		setIfNil(&s.CompleteFromUnix, since)
		gap := storage.AuthGap{FromUnix: since, ToUnix: c.reached(p, since), Cursor: p.cursor, Reason: p.stopped, Statuses: p.statuses}
		if err := c.readOthers(ctx, s, &gap, authOthersShare); err != nil {
			return err
		}
		s.Gaps = addGap(s.Gaps, gap)
	}
	return c.save(ctx, s)
}

func (c *authCollector) save(ctx context.Context, s *storage.AuthSourceState) error {
	return c.db.AuthEvents().SaveSource(ctx, c.host.ID, c.host.ProjectID, s)
}

// reached is the time a pass that stopped got back to.
func (c *authCollector) reached(p *authPass, since int64) int64 {
	if p.events == 0 {
		return c.now.Unix()
	}
	return max(min(p.lastUs/1_000_000, c.now.Unix()), since)
}

func readable(s storage.AuthSourceStatus) bool { return s.Available }

// addStatuses adds what the state of a log has room for.
func addStatuses(to, statuses []storage.AuthSourceStatus) []storage.AuthSourceStatus {
	for _, st := range statuses {
		if len(to) < authMaxStatuses && len(st.Source)+len(st.Path) <= authMaxPath {
			st.Reason = hostaudit.OneLine(st.Reason)
			to = append(to, st)
		}
	}
	return to
}

// mergeStatuses replaces what is known about each file or journal. The collector
// mentions wtmpdb only to say that it does not read it.
func mergeStatuses(old, statuses []storage.AuthSourceStatus) []storage.AuthSourceStatus {
	for _, st := range statuses {
		if st.Source == "wtmpdb" {
			continue
		}
		i := slices.IndexFunc(old, func(o storage.AuthSourceStatus) bool { return o.Source == st.Source && o.Path == st.Path })
		if i < 0 {
			old = addStatuses(old, []storage.AuthSourceStatus{st})
		} else {
			old[i] = st
		}
	}
	return old
}

func setIfNil(to **int64, v int64) {
	if *to == nil {
		*to = &v
	}
}

// setComplete works out since when a log is complete, now that it was
// read back to since with these statuses. Before that nothing changes,
// unless the log starts later: what it had then is gone.
func (c *authCollector) setComplete(s *storage.AuthSourceState, statuses []storage.AuthSourceStatus, since int64) {
	var reach *int64
	empty := true
	for _, st := range statuses {
		if st.CoversFromTs != nil && (reach == nil || *st.CoversFromTs < *reach) {
			reach = st.CoversFromTs
		}
		if st.Available && st.Reason != "the log is empty" && st.Reason != "no records with a time were found" {
			empty = false
		}
	}
	switch {
	case reach != nil:
		setIfNil(&s.CompleteFromUnix, since)
		if *reach > since {
			from := max(*s.CompleteFromUnix, *reach)
			s.CompleteFromUnix = &from
		}
	case empty:
		// It does not say since when it is empty, only that it is now.
		setIfNil(&s.CompleteFromUnix, c.now.Unix())
	default:
		s.CompleteFromUnix = nil
	}
}

// addGap adds the newest gap. Beyond authMaxGaps the two oldest become
// one that nothing can fill any more.
func addGap(gaps []storage.AuthGap, g storage.AuthGap) []storage.AuthGap {
	gaps = append([]storage.AuthGap{g}, gaps...)
	if n := len(gaps); n > authMaxGaps {
		a, b := gaps[n-2], gaps[n-1]
		gaps = append(gaps[:n-2], storage.AuthGap{
			FromUnix: min(a.FromUnix, b.FromUnix), ToUnix: max(a.ToUnix, b.ToUnix), Reason: "too many gaps to come back to",
		})
	}
	return gaps
}

// fillGaps spends the time that is left on what earlier collections, and
// this one, did not get to, the newest first.
func (c *authCollector) fillGaps(ctx context.Context) error {
	if err := c.goOnWithOthers(ctx); err != nil {
		return err
	}
	for _, g := range authLogGroups {
		s := c.states[g.name]
		gaps := slices.DeleteFunc(s.Gaps, func(gap storage.AuthGap) bool { return gap.ToUnix <= s.PrunedBeforeUnix })
		s.Gaps = slices.Clone(gaps)
		for _, gap := range gaps {
			if gap.Cursor == "" || time.Since(c.start) > c.limits.budget {
				continue
			}
			if err := c.fillGap(ctx, s, gap); err != nil {
				return err
			}
		}
	}
	return nil
}

// fillGap goes on with one gap of s. Not getting anywhere is no error:
// the gap is still there.
func (c *authCollector) fillGap(ctx context.Context, s *storage.AuthSourceState, gap storage.AuthGap) error {
	at := slices.IndexFunc(s.Gaps, func(g storage.AuthGap) bool { return g.Cursor == gap.Cursor })
	p, err := c.read(ctx, map[string]any{}, gap.Cursor, c.limits.budget)
	if err != nil {
		c.warn("could not go on with an earlier collection: " + err.Error())
		return ctx.Err()
	}
	s.Statuses = mergeStatuses(s.Statuses, p.statuses)
	gap.Statuses = addStatuses(gap.Statuses, p.statuses)
	switch {
	case p.lost:
		gap.Cursor, gap.Reason = "", "the log changed and the place was not found again"
	case p.stopped != "":
		if p.events > 0 {
			gap.ToUnix = min(gap.ToUnix, c.reached(p, gap.FromUnix))
		}
		gap.Cursor, gap.Reason = p.cursor, p.stopped
	default:
		if s.CompleteFromUnix != nil {
			c.setComplete(s, gap.Statuses, gap.FromUnix)
		}
		s.Gaps = slices.Delete(s.Gaps, at, at+1)
		return c.save(ctx, s)
	}
	s.Gaps[at] = gap
	return c.save(ctx, s)
}

// warnStates reports the open gaps, and the logs that cannot be read.
func (c *authCollector) warnStates() {
	for _, g := range authLogGroups {
		s := c.states[g.name]
		for _, gap := range s.Gaps {
			next := "the next collection goes on there"
			if gap.Cursor == "" {
				next = "they cannot be read any more"
			}
			c.warn(fmt.Sprintf("%s: events from %s to %s are missing (%s): %s", strings.Join(g.sources, ", "),
				utcTime(gap.FromUnix), utcTime(gap.ToUnix), gap.Reason, next))
		}
	}
	for _, g := range authLogGroups {
		s := c.states[g.name]
		if slices.ContainsFunc(s.Statuses, readable) {
			continue
		}
		for _, st := range s.Statuses {
			c.warn(st.Path + ": " + st.Reason)
		}
	}
}

func utcTime(unix int64) string { return time.Unix(unix, 0).UTC().Format(time.RFC3339) }

// AuthCoverage says since when a host's timeline is complete: every
// event of its logs from FromUnix to ToUnix is stored.
type AuthCoverage struct {
	// FromUnix is nil when that is not known, or nothing was read.
	FromUnix *int64
	// ToUnix is when the logs were read last; 0 for never.
	ToUnix int64
	Gaps   []storage.AuthGap
}

// authStateCoverage is the coverage of one log.
func authStateCoverage(s *storage.AuthSourceState) AuthCoverage {
	cov := AuthCoverage{ToUnix: s.ReadAtUnix, Gaps: s.Gaps}
	if s.ReadAtUnix == 0 || s.CompleteFromUnix == nil {
		return cov
	}
	from := max(*s.CompleteFromUnix, s.PrunedBeforeUnix)
	for _, gap := range s.Gaps {
		from = max(from, gap.ToUnix)
	}
	cov.FromUnix = &from
	return cov
}

// AuthEventsCoverage is the coverage of each log that is a history, and
// of all of them together. A log that was never readable, like the btmp
// of a system without one, does not count for the latter.
func AuthEventsCoverage(states map[string]*storage.AuthSourceState) (all AuthCoverage, logs map[string]AuthCoverage) {
	logs = map[string]AuthCoverage{}
	from, known := int64(0), true
	for name, s := range states {
		if name == storage.AuthSourceUtmp {
			continue
		}
		cov := authStateCoverage(s)
		logs[name] = cov
		if cov.ToUnix == 0 {
			continue
		}
		if all.ToUnix == 0 || cov.ToUnix < all.ToUnix {
			all.ToUnix = cov.ToUnix
		}
		if cov.FromUnix == nil {
			known = false
		} else {
			from = max(from, *cov.FromUnix)
		}
		all.Gaps = append(all.Gaps, cov.Gaps...)
	}
	if known && all.ToUnix != 0 {
		all.FromUnix = &from
	}
	return all, logs
}
