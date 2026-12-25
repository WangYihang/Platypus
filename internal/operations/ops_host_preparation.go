package operations

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// How far a host is that gets its plugins (docs/design/host-preparing.md).

// States of a round.
const (
	PreparationNone        = "none"
	PreparationRunning     = "running"
	PreparationInterrupted = "interrupted"
	PreparationFailed      = "failed"
	PreparationDone        = "done"
)

// When an estimate is honest, and from when it is rounded.
const (
	estimatePlugins = 3
	estimateBytes   = 1 << 20
	estimateMS      = 1000
	estimateCoarse  = 10
)

// HostPreparing is the short form in the list of hosts: a round that runs, or
// ended without all plugins.
type HostPreparing struct {
	Kind   string `json:"kind" enums:"first,upgrade" jsonschema:"first: a new host gets its plugins. upgrade: it gets those that changed with the server."`
	State  string `json:"state" enums:"running,failed" jsonschema:"running: plugins are being installed. failed: some could not be installed."`
	Total  int    `json:"total"`
	Done   int    `json:"done"`
	Failed int    `json:"failed"`
}

// PreparationMilestone is a group of plugins (PluginGroup) in a first round.
type PreparationMilestone struct {
	Group string `json:"group" enums:"terminal,files,system,services,security"`
	// Percent is the share of the bytes when it is reached.
	Percent int `json:"percent"`
	Total   int `json:"total"`
	Done    int `json:"done"`
	Failed  int `json:"failed"`
}

// PreparedPluginView is one attempt to install a plugin. Times are Unix
// milliseconds of the server.
type PreparedPluginView struct {
	Round      string `json:"round"`
	PluginID   string `json:"plugin_id"`
	Version    string `json:"version"`
	Group      string `json:"group" enums:"terminal,files,system,services,security"`
	Bytes      int64  `json:"bytes"`
	Attempt    int    `json:"attempt"`
	State      string `json:"state" enums:"downloading,installing,installed,failed"`
	StartedAt  int64  `json:"started_at"`
	ReceivedAt int64  `json:"received_at,omitempty"`
	EndedAt    int64  `json:"ended_at,omitempty"`
	// Code says why it failed, for programs; Error is the text of the agent.
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

// PreparationRound is a round without its plugins.
type PreparationRound struct {
	ID        string `json:"id"`
	Kind      string `json:"kind" enums:"first,upgrade"`
	State     string `json:"state" enums:"running,interrupted,failed,done"`
	StartedAt int64  `json:"started_at"`
	EndedAt   int64  `json:"ended_at,omitempty"`
	// ElapsedMS is how long it ran, without the time that the host was away.
	ElapsedMS int64 `json:"elapsed_ms"`
	Total     int   `json:"total"`
	Done      int   `json:"done"`
	Failed    int   `json:"failed"`
}

// HostPreparationView is the newest round of a host.
type HostPreparationView struct {
	State string `json:"state" enums:"none,running,interrupted,failed,done"`
	// Round is absent when there is none.
	Round *PreparationRound `json:"round,omitempty"`
	// Percent is the share of the bytes that are installed.
	Percent int `json:"percent"`
	// SecondsLeft is absent while nothing can be said.
	SecondsLeft *int64                 `json:"seconds_left,omitempty"`
	Milestones  []PreparationMilestone `json:"milestones"`

	// Details: the caller has plugins:read. The rest is absent without it.
	Details bool `json:"details"`
	// Current is the attempt that runs, or the last one that ended.
	Current *PreparedPluginView `json:"current,omitempty"`
	// Failures are the plugins that the newest round could not install.
	Failures []PreparedPluginView `json:"failures"`
	// Rounds are all that are kept, the newest first, and Plugins the attempts
	// in them that changed after the one asked for, the oldest first. Next is
	// what to ask for then.
	Rounds  []PreparationRound   `json:"rounds"`
	Plugins []PreparedPluginView `json:"plugins"`
	Next    int64                `json:"next"`
}

// HostPreparationRequest reads the rounds of a host.
type HostPreparationRequest struct {
	HostTarget
	After int64 `json:"after,omitempty"`
}

func (r *HostPreparationRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ListPreparationsRequest lists the newest round of each host of a project.
type ListPreparationsRequest struct {
	Project string `json:"project"`
	Limit   int    `json:"limit,omitempty"`
}

func (r *ListPreparationsRequest) scope() Scope { return Scope{Project: r.Project} }

// PreparedHost is a host of ListPreparations.
type PreparedHost struct {
	HostID string `json:"host_id"`
	// Name is the alias of the host, or else its hostname.
	Name  string           `json:"name"`
	Round PreparationRound `json:"round"`
}

// PreparedHosts is the answer of ListPreparations.
type PreparedHosts struct {
	Hosts []PreparedHost `json:"hosts"`
}

// RetryPreparationRequest installs what a host lacks, now.
type RetryPreparationRequest struct {
	HostTarget
	// Relay is that of HostLogsRequest.
	Relay func(agentID string) bool `json:"-"`
}

func (r *RetryPreparationRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// PreparationRetried says whether Relay served the request.
type PreparationRetried struct{ Relayed bool }

var preparationPages = pageBounds{def: 50, max: 200}

func (s *Service) registerHostPreparation() {
	s.HostPreparation = define(s, Spec{Name: "host_preparation", Action: authz.HostsRead, Reach: ReachHost}, s.hostPreparation)
	s.ListPreparations = define(s, Spec{Name: "list_preparations", Action: authz.HostsRead, Reach: ReachFiltered}, s.listPreparations)
	s.RetryPreparation = define(s, Spec{
		Name: "retry_preparation", Action: authz.PluginsManage, SideEffect: Additive, Reach: ReachHost,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "host.prepare_retry", Target: TargetHost},
	}, s.retryPreparation)
}

func (s *Service) hostPreparation(ctx context.Context, c *Call, req *HostPreparationRequest) (*HostPreparationView, error) {
	rounds, err := s.db.HostPreparations().List(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the preparation", Err: err}
	}
	details, err := s.allowed(ctx, c, authz.PluginsRead)
	if err != nil {
		return nil, err
	}
	now := s.now()
	online := HostOnline(c.Host, now)
	out := &HostPreparationView{
		State: PreparationNone, Milestones: []PreparationMilestone{}, Details: details,
		Failures: []PreparedPluginView{}, Rounds: []PreparationRound{}, Plugins: []PreparedPluginView{},
	}
	if len(rounds) == 0 {
		return out, nil
	}
	newest := rounds[0]
	round := roundView(newest, online, now)
	out.State, out.Round, out.Next = round.State, &round, newest.Seq
	out.progress(newest, now)
	if !details {
		return out, nil
	}
	for i, r := range rounds {
		out.Rounds = append(out.Rounds, roundView(r, online && i == 0, now))
	}
	for _, r := range slices.Backward(rounds) {
		out.changed(r, req.After)
	}
	out.steps(newest)
	return out, nil
}

func roundView(r *storage.HostPreparation, online bool, now time.Time) PreparationRound {
	v := PreparationRound{
		ID: r.ID, Kind: r.Kind, State: PreparationDone, StartedAt: r.StartedAt, EndedAt: r.EndedAt,
		ElapsedMS: r.EarlierMS + r.UpdatedAt - r.ResumedAt, Total: r.Total, Done: r.Done, Failed: r.Failed,
	}
	switch {
	case r.EndedAt == 0 && online && r.Running(now):
		v.State, v.ElapsedMS = PreparationRunning, r.EarlierMS+max(now.UnixMilli()-r.ResumedAt, 0)
	case r.EndedAt == 0:
		v.State = PreparationInterrupted
	case r.Failed > 0:
		v.State = PreparationFailed
	}
	return v
}

// progress sets the milestones, how much is done and what is left.
func (v *HostPreparationView) progress(r *storage.HostPreparation, now time.Time) {
	stones := map[string]*PreparationMilestone{}
	bytes := map[string]int64{}
	var all, done, lately, plugins int64
	for _, a := range r.Last() {
		m := stones[a.Group]
		if m == nil {
			m = &PreparationMilestone{Group: a.Group}
			stones[a.Group] = m
		}
		m.Total++
		bytes[a.Group] += a.Bytes
		all += a.Bytes
		switch {
		case a.Installed():
			m.Done++
			done += a.Bytes
			if a.StartedAt >= r.ResumedAt {
				lately += a.Bytes
				plugins++
			}
		case a.Code != "":
			m.Failed++
		}
	}
	v.Percent = percent(done, all)
	if r.Kind == storage.PreparationFirst {
		var upTo int64
		for _, g := range SystemPluginGroups {
			if m := stones[g.Name]; m != nil {
				upTo += bytes[g.Name]
				m.Percent = percent(upTo, all)
				v.Milestones = append(v.Milestones, *m)
			}
		}
	}
	if v.State == PreparationRunning {
		v.SecondsLeft = secondsLeft(all-done, lately, plugins, now.UnixMilli()-r.ResumedAt)
	}
}

func percent(part, all int64) int {
	if all <= 0 {
		return 100
	}
	return int(part * 100 / all)
}

// secondsLeft is the time for left at the pace so far, or nil while that says
// little.
func secondsLeft(left, done, plugins, ms int64) *int64 {
	if plugins < estimatePlugins || done < estimateBytes || ms < estimateMS {
		return nil
	}
	s := max((left*ms/done+999)/1000, 1)
	if s > estimateCoarse {
		s = (s + 4) / 5 * 5
	}
	return &s
}

// changed adds the attempts of r that changed after seq.
func (v *HostPreparationView) changed(r *storage.HostPreparation, seq int64) {
	for i := range r.Plugins {
		if a := &r.Plugins[i]; a.Seq > seq && a.StartedAt > 0 {
			v.Plugins = append(v.Plugins, attemptView(r.ID, a))
		}
	}
}

// steps sets what r does now and what failed.
func (v *HostPreparationView) steps(r *storage.HostPreparation) {
	var current *storage.PreparedPlugin
	for i := range r.Plugins {
		a := &r.Plugins[i]
		if a.StartedAt > 0 && (current == nil || a.StartedAt >= current.StartedAt) {
			current = a
		}
	}
	if current != nil {
		step := attemptView(r.ID, current)
		v.Current = &step
	}
	for _, a := range r.Last() {
		if a.Code != "" {
			v.Failures = append(v.Failures, attemptView(r.ID, a))
		}
	}
}

func attemptView(round string, a *storage.PreparedPlugin) PreparedPluginView {
	v := PreparedPluginView{
		Round: round, PluginID: a.ID, Version: a.Version, Group: a.Group, Bytes: a.Bytes, Attempt: a.Attempt, State: "downloading",
		StartedAt: a.StartedAt, ReceivedAt: a.ReceivedAt, EndedAt: a.EndedAt, Code: a.Code, Error: a.Error,
	}
	switch {
	case a.Code != "":
		v.State = "failed"
	case a.EndedAt > 0:
		v.State = "installed"
	case a.ReceivedAt > 0:
		v.State = "installing"
	}
	return v
}

func (s *Service) listPreparations(ctx context.Context, c *Call, req *ListPreparationsRequest) (*PreparedHosts, error) {
	rounds, err := s.db.HostPreparations().Recent(ctx, c.visible(), req.Project, boundedLimit(req.Limit, preparationPages))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the preparations", Err: err}
	}
	now := s.now()
	out := &PreparedHosts{Hosts: make([]PreparedHost, len(rounds))}
	for i, r := range rounds {
		out.Hosts[i] = PreparedHost{HostID: r.HostID, Name: r.HostName, Round: roundView(r, true, now)}
	}
	return out, nil
}

// preparing are the short forms for a page of hosts.
func (s *Service) preparing(ctx context.Context, hostIDs []string, now time.Time) (map[string]*HostPreparing, error) {
	rounds, err := s.db.HostPreparations().Current(ctx, hostIDs, now)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the preparations", Err: err}
	}
	out := make(map[string]*HostPreparing, len(rounds))
	for id, r := range rounds {
		v := &HostPreparing{Kind: r.Kind, State: PreparationRunning, Total: r.Total, Done: r.Done, Failed: r.Failed}
		if r.EndedAt > 0 {
			v.State = PreparationFailed
		}
		out[id] = v
	}
	return out, nil
}

func (s *Service) retryPreparation(ctx context.Context, c *Call, req *RetryPreparationRequest) (*PreparationRetried, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	if req.Relay != nil && req.Relay(agentID) {
		return &PreparationRetried{Relayed: true}, nil
	}
	if s.links == nil || s.agentLinks.SystemPlugins == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "this server installs no plugins")
	}
	sess, _, ok := s.links.GetLocal(agentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "the host is offline")
	}
	busy := s.installing(agentID)
	if !busy.TryLock() {
		return &PreparationRetried{}, nil // it is at it
	}
	dr := drain.FromContext(ctx)
	host, over := c.Host, dr.TrackLink()
	work, end := dr.UntilBegin(context.WithoutCancel(ctx))
	go func() {
		defer over()
		defer busy.Unlock()
		defer end()
		_ = log.Guard("installing the plugins of a host again", func() error {
			s.installPlugins(work, sess, host)
			return nil
		})
	}()
	return &PreparationRetried{}, nil
}

// installing is the lock for installing plugins on an agent.
func (s *Service) installing(agentID string) *sync.Mutex {
	m, _ := s.busy.LoadOrStore(agentID, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// installPlugins brings the plugins of a host to what this server has. The
// caller has the lock of installing.
func (s *Service) installPlugins(ctx context.Context, sess *link.Session, host *storage.Host) {
	sess.SetPreparing(true)
	defer prepared(ctx, sess)
	ctx, cancel := context.WithTimeout(ctx, pluginSyncTimeout)
	defer cancel()
	s.agentLinks.SystemPlugins(ctx, core.Streams(sess, authz.AsAgent()), host)
	s.givePluginSettings(ctx, host)
}
