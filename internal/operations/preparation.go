package operations

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A round in which a host gets its plugins, as its page and its log show it
// (docs/design/host-preparing.md).

// Codes of a failed attempt that are not from the agent.
const (
	PrepareInterrupted = "interrupted" // the link ended meanwhile
	PrepareTimeout     = "timeout"
	PrepareNotSent     = "not_sent" // the build did not reach the agent whole
	PrepareOther       = "other"
)

const (
	// prepareSaveEvery is how often a round that changes is written, and
	// prepareRenewEvery one that does not. That is well under
	// storage.PreparationStale.
	prepareSaveEvery  = time.Second
	prepareRenewEvery = 10 * time.Second
	// prepareErrorMost is how much is kept of a text from the agent, and
	// prepareCodeMost of its code.
	prepareErrorMost = 500
	prepareCodeMost  = 64
	// prepareSaveTimeout is how long the database may take.
	prepareSaveTimeout = 5 * time.Second
	// prepareEndRetry is the first pause before the end of a round is written
	// again, each one is twice as long, and prepareEndTries how often.
	prepareEndRetry = 2 * time.Second
	prepareEndTries = 5
)

// PlannedPlugin is a plugin that a round installs.
type PlannedPlugin struct {
	ID, Version string
	Bytes       int64
}

// Preparation writes down a round while it runs. The methods of a nil one do
// nothing.
type Preparation struct {
	db   *storage.DB
	host *storage.Host
	now  func() time.Time
	// known are the failures that were told before.
	known map[string]string
	// quiet: this round was told of, with doneBefore plugins done.
	quiet      bool
	doneBefore int

	mu     sync.Mutex
	round  *storage.HostPreparation
	edited bool

	saving sync.Mutex
	stop   chan struct{}
	kept   sync.WaitGroup
}

// BeginPreparation notes that plan is going to be installed on host over the
// link writer. have are the versions of the plugins that the host has. A round
// that was cut off goes on, as does one whose failed plugins are tried again.
// It returns nil when there is nothing to do.
func BeginPreparation(ctx context.Context, db *storage.DB, host *storage.Host, writer string, plan []PlannedPlugin, have map[string]string) *Preparation {
	return beginPreparation(ctx, db, host, writer, plan, have, time.Now)
}

func beginPreparation(ctx context.Context, db *storage.DB, host *storage.Host, writer string, plan []PlannedPlugin, have map[string]string, now func() time.Time) *Preparation {
	if db == nil {
		return nil
	}
	old, err := db.HostPreparations().Latest(ctx, host.ID)
	if err != nil {
		log.L.Warn("host preparation: load", "host_id", host.ID, "error", err.Error())
		return nil
	}
	// Rounds of one link must differ too: the end of the last may still be tried.
	writer += "/" + uuid.NewString()
	p := &Preparation{db: db, host: host, now: now, known: map[string]string{}, stop: make(chan struct{})}
	resumed := goesOn(old, plan)
	switch {
	case resumed:
		p.quiet, p.doneBefore = old.EndedAt > 0, old.Done
		if p.quiet {
			for _, a := range old.Last() {
				p.known[a.ID] = a.Code
			}
		}
		if err := db.HostPreparations().Take(ctx, old.ID, writer); err != nil {
			log.L.Warn("host preparation: take over", "host_id", host.ID, "error", err.Error())
			return nil
		}
		p.round = resumeRound(old, plan, have, p.now().UnixMilli())
	case len(plan) == 0:
		return nil
	default:
		p.round = newRound(host, old, plan, have, p.now().UnixMilli())
	}
	p.round.Writer = writer
	_, _ = p.save(true)
	if !resumed {
		if err := db.HostPreparations().Prune(ctx, host.ID); err != nil {
			log.L.Warn("host preparation: forget old rounds", "host_id", host.ID, "error", err.Error())
		}
	}
	p.kept.Go(p.keep)
	return p
}

// goesOn reports whether plan is the rest of old, or what failed in it.
func goesOn(old *storage.HostPreparation, plan []PlannedPlugin) bool {
	if old == nil || old.EndedAt > 0 && old.Failed == 0 {
		return false
	}
	if old.EndedAt == 0 {
		return true
	}
	last := old.Last()
	return !slices.ContainsFunc(plan, func(p PlannedPlugin) bool {
		return !slices.ContainsFunc(last, func(a *storage.PreparedPlugin) bool {
			return a.ID == p.ID && a.Version == p.Version && a.Code != ""
		})
	})
}

func newRound(host *storage.Host, old *storage.HostPreparation, plan []PlannedPlugin, have map[string]string, now int64) *storage.HostPreparation {
	r := &storage.HostPreparation{
		ID: uuid.NewString(), HostID: host.ID, ProjectID: host.ProjectID, Kind: storage.PreparationFirst, StartedAt: now,
	}
	r.ResumedAt = now
	for id := range have {
		if !ChosenPlugin(id) {
			r.Kind = storage.PreparationUpgrade
			break
		}
	}
	if old != nil {
		r.Seq = old.Seq
	}
	addPlanned(r, plan)
	return r
}

// resumeRound brings r to what the host has now, and adds the attempts of plan.
func resumeRound(r *storage.HostPreparation, plan []PlannedPlugin, have map[string]string, now int64) *storage.HostPreparation {
	r.EarlierMS += r.UpdatedAt - r.ResumedAt
	r.ResumedAt, r.EndedAt = now, 0
	r.Plugins = slices.DeleteFunc(r.Plugins, func(a storage.PreparedPlugin) bool { return a.StartedAt == 0 })
	for _, a := range r.Last() {
		planned := slices.ContainsFunc(plan, func(p PlannedPlugin) bool { return p.ID == a.ID })
		switch {
		case a.EndedAt == 0:
			a.EndedAt = max(r.UpdatedAt, a.StartedAt)
			if have[a.ID] != a.Version {
				a.Code, a.Moot = PrepareInterrupted, !planned
			}
		case a.Code != "" && !planned:
			a.Moot = true
		default:
			continue
		}
		r.Seq++
		a.Seq = r.Seq
	}
	addPlanned(r, plan)
	r.Trim()
	return r
}

func addPlanned(r *storage.HostPreparation, plan []PlannedPlugin) {
	for _, p := range plan {
		addAttempt(r, storage.PreparedPlugin{ID: p.ID, Version: p.Version, Bytes: p.Bytes})
	}
	r.Count()
}

func addAttempt(r *storage.HostPreparation, a storage.PreparedPlugin) {
	r.Seq++
	a.Seq, a.Attempt = r.Seq, 1
	a.Group, _ = PluginGroupOf(a.ID)
	for i := range r.Plugins {
		if r.Plugins[i].ID == a.ID {
			a.Attempt = r.Plugins[i].Attempt + 1
		}
	}
	r.Plugins = append(r.Plugins, a)
}

// edit changes the last attempt of a plugin.
func (p *Preparation) edit(id string, do func(a *storage.PreparedPlugin, now int64)) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range slices.Backward(p.round.Plugins) {
		if a := &p.round.Plugins[i]; a.ID == id {
			p.round.Seq++
			a.Seq = p.round.Seq
			do(a, p.now().UnixMilli())
			p.round.Count()
			p.edited = true
			return
		}
	}
}

// Start notes that the server begins to send a plugin.
func (p *Preparation) Start(id string) {
	p.edit(id, func(a *storage.PreparedPlugin, now int64) { a.StartedAt = now })
}

// Progress takes in what the agent says while it installs a plugin.
func (p *Preparation) Progress(id string, f *v2pb.PluginInstallProgress) {
	if f.GetPhase() == v2pb.PluginInstallProgress_PHASE_VERIFY_SHA {
		p.edit(id, func(a *storage.PreparedPlugin, now int64) { a.ReceivedAt = now })
	}
}

// Finish notes how an attempt ended: with no code, the plugin is installed.
func (p *Preparation) Finish(id, code, text string) {
	p.edit(id, func(a *storage.PreparedPlugin, now int64) {
		a.EndedAt, a.Code, a.Error = now, string(clipUTF8([]byte(code), prepareCodeMost)), TruncateForAudit(text, prepareErrorMost)
	})
}

// Again adds another attempt of a plugin that failed.
func (p *Preparation) Again(plan PlannedPlugin) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	addPlanned(p.round, []PlannedPlugin{plan})
	p.edited = true
}

// Suspend ends the writing of a round that the next link goes on with.
func (p *Preparation) Suspend() {
	if p != nil {
		_, _ = p.leave(func(int64) {})
	}
}

// End ends the round. What was not tried has failed with code. If the database
// does not take it, that goes on in the background: the host is ready, and
// would be shown as interrupted until its next link.
func (p *Preparation) End(ctx context.Context, code string) {
	if p == nil {
		return
	}
	mine, err := p.leave(func(now int64) {
		for _, a := range p.round.Last() {
			if a.EndedAt == 0 {
				p.round.Seq++
				a.Seq, a.EndedAt, a.Code = p.round.Seq, now, code
				a.StartedAt = max(a.StartedAt, now)
			}
		}
		p.round.Count()
		p.round.EndedAt = now
	})
	if err != nil {
		go p.endLater(ctx)
	} else if mine {
		p.tell(ctx)
	}
}

func (p *Preparation) endLater(ctx context.Context) {
	pause := prepareEndRetry
	for range prepareEndTries {
		time.Sleep(pause)
		pause *= 2
		if mine, err := p.save(true); err == nil {
			if mine {
				p.tell(ctx)
			}
			return
		}
	}
}

func (p *Preparation) leave(do func(now int64)) (mine bool, err error) {
	close(p.stop)
	p.kept.Wait()
	p.mu.Lock()
	do(p.now().UnixMilli())
	p.mu.Unlock()
	return p.save(true)
}

// keep writes the round while it runs.
func (p *Preparation) keep() {
	t := time.NewTicker(prepareSaveEvery)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			_, _ = p.save(false)
		}
	}
}

// save writes the round if it changed or has to be renewed, or in any case,
// and reports whether it is still written over this link.
func (p *Preparation) save(always bool) (mine bool, err error) {
	p.saving.Lock()
	defer p.saving.Unlock()
	p.mu.Lock()
	now := p.now()
	if !always && !p.edited && now.Sub(time.UnixMilli(p.round.UpdatedAt)) < prepareRenewEvery {
		p.mu.Unlock()
		return true, nil
	}
	p.edited = false
	p.round.UpdatedAt = now.UnixMilli()
	row := *p.round
	row.Plugins = slices.Clone(row.Plugins)
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), prepareSaveTimeout)
	defer cancel()
	mine, err = p.db.HostPreparations().Save(ctx, &row)
	if err != nil {
		log.L.Warn("host preparation: save", "host_id", p.host.ID, "error", err.Error())
	}
	return mine, err
}

// tell writes the entries of the host's timeline: one for the round and one
// for each plugin that failed. A round that went on to no other end than it had
// before has none.
func (p *Preparation) tell(ctx context.Context) {
	r := p.round
	var failed []*storage.PreparedPlugin
	for _, a := range r.Last() {
		if code, told := p.known[a.ID]; a.Code != "" && (!told || code != a.Code) {
			failed = append(failed, a)
		}
	}
	if p.quiet && len(failed) == 0 && r.Done <= p.doneBefore {
		return
	}
	outcome := storage.OutcomeSuccess
	if r.Failed > 0 {
		outcome = storage.OutcomeError
	}
	p.record(ctx, "host.prepared", outcome, map[string]any{
		"kind": r.Kind, "total": r.Total, "done": r.Done, "failed": r.Failed, "duration_ms": r.EarlierMS + r.EndedAt - r.ResumedAt,
	})
	for _, a := range failed {
		p.record(ctx, "host.prepare_failed", storage.OutcomeError, map[string]any{
			"plugin_id": a.ID, "version": a.Version, "code": a.Code, "message": a.Error,
		})
	}
}

func (p *Preparation) record(ctx context.Context, action, outcome string, meta map[string]any) {
	meta["round"] = p.round.ID
	project, label := p.host.ProjectID, p.host.Hostname
	if label == "" {
		label = p.host.ID
	}
	activity.RecordWithContext(ctx, activity.Input{
		ActorType: storage.ActorTypeSystem, ActorUser: "system:reconcile", ProjectID: &project,
		Category: storage.CategoryAgent, Action: action, TargetType: "host", TargetID: p.host.ID, TargetLabel: label,
		Outcome: outcome, At: time.UnixMilli(p.round.EndedAt).UTC(), Meta: meta,
	})
}
