package operations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Mutes: messages about alerts that are held back for a while. The alerts
// themselves open and end as always.

const (
	// MaxAlertMutes is how many mutes a project may have that are not over.
	MaxAlertMutes = 100
	// maxMuteLength is how long a mute may be, and how far ahead it may begin.
	maxMuteLength    = 30 * 24 * time.Hour
	maxMuteReasonLen = 500
)

// AlertMuteView is a mute as the API shows it. Times are Unix milliseconds.
type AlertMuteView struct {
	ID string `json:"id"`
	// HostID or Tag, a key or key=value, says which hosts it is for; without
	// both it is for all.
	HostID string `json:"host_id,omitempty"`
	// Hostname is absent when the host is deleted.
	Hostname string `json:"hostname,omitempty"`
	Tag      string `json:"tag,omitempty"`
	// RuleID is absent for all rules.
	RuleID string `json:"rule_id,omitempty"`
	// RuleName and RuleKind are absent when the rule is deleted.
	RuleName string `json:"rule_name,omitempty"`
	RuleKind string `json:"rule_kind,omitempty"`
	// DefaultName: the rule has the name that its kind gives it.
	DefaultName   bool   `json:"default_name,omitempty"`
	StartsAtMs    int64  `json:"starts_at_ms"`
	EndsAtMs      int64  `json:"ends_at_ms"`
	Reason        string `json:"reason,omitempty"`
	CreatedBy     string `json:"created_by"`
	CreatedByName string `json:"created_by_name,omitempty"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	// EndedBy is who ended it early.
	EndedBy     string `json:"ended_by,omitempty"`
	EndedByName string `json:"ended_by_name,omitempty"`
}

// AlertMutesPage is one page of mutes.
type AlertMutesPage struct {
	Mutes      []AlertMuteView `json:"mutes"`
	NextCursor string          `json:"next_cursor,omitempty"`
}

// ListAlertMutesRequest lists a project's mutes: the running, the planned, then
// those that are over, each with the last to end first.
type ListAlertMutesRequest struct {
	Project string
	// Current leaves out those that are over.
	Current bool
	// HostID leaves out those that are not for this host.
	HostID string
	ListPage
}

func (r *ListAlertMutesRequest) scope() Scope { return Scope{Project: r.Project} }

// CreateAlertMuteRequest holds back messages about alerts.
type CreateAlertMuteRequest struct {
	Project string `json:"-"`
	// HostID or Tag, a key or key=value, says which hosts; without both it is
	// all of the project.
	HostID string `json:"host_id,omitempty"`
	Tag    string `json:"tag,omitempty" example:"env=staging"`
	// RuleID is the only rule to mute. Without it all are, except for a login
	// after failed attempts.
	RuleID string `json:"rule_id,omitempty"`
	// StartsAtMs is now when absent, and at most 30 days ahead.
	StartsAtMs int64 `json:"starts_at_ms,omitempty"`
	// EndsAtMs is at most 30 days after the start.
	EndsAtMs int64 `json:"ends_at_ms" example:"1798790400000"`
	// Reason says why, at most 500 bytes.
	Reason string `json:"reason,omitempty" example:"Move to the new rack"`
}

func (r *CreateAlertMuteRequest) scope() Scope { return Scope{Project: r.Project} }

// AlertMuteRequest names a mute of a project.
type AlertMuteRequest struct {
	Project string
	ID      string
}

func (r *AlertMuteRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertMute, ID: r.ID}}
}

// MoveAlertMuteEndRequest changes when a mute ends.
type MoveAlertMuteEndRequest struct {
	Project string `json:"-"`
	ID      string `json:"-"`
	// EndsAtMs is at most 30 days after the start.
	EndsAtMs int64 `json:"ends_at_ms" example:"1798790400000"`
}

func (r *MoveAlertMuteEndRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertMute, ID: r.ID}}
}

func (s *Service) registerAlertMutes() {
	spec := func(name, action string, needs authz.Action, effect SideEffect, reach ReachRule) Spec {
		return Spec{Name: name, Action: needs, Reach: reach, SideEffect: effect, Audit: &AuditSpec{
			Category: storage.CategoryAdmin, Action: "alert_mute." + action, Target: TargetProject,
		}}
	}
	list := spec("list_alert_mutes", "list", authz.HostsRead, ReadOnly, ReachFiltered)
	list.Audit = &AuditSpec{Category: storage.CategoryProject, Action: "alert_mute.list", Reads: true}
	s.ListAlertMutes = define(s, list, s.listAlertMutes)
	s.CreateAlertMute = define(s, spec("create_alert_mute", "create", authz.AlertsAck, Destructive, ReachFiltered), s.createAlertMute)
	s.MoveAlertMuteEnd = define(s, spec("move_alert_mute_end", "move_end", authz.AlertsAck, Destructive, ReachHost), s.moveAlertMuteEnd)
	s.EndAlertMute = define(s, spec("end_alert_mute", "end", authz.AlertsAck, Additive, ReachHost), s.endAlertMute)
}

func (s *Service) listAlertMutes(ctx context.Context, c *Call, req *ListAlertMutesRequest) (*AlertMutesPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	kinds, err := s.visibleAlertKinds(ctx, c)
	if err != nil {
		return nil, err
	}
	f := storage.MuteFilter{ProjectID: c.Resource.ProjectID, HostID: req.HostID, Kinds: kinds, Now: s.now(), PageOpts: page}
	if req.Current {
		f.EndsAfter = f.Now.UnixMilli()
	}
	rows, next, err := s.db.Alerts().MutesPage(ctx, c.visible(), f)
	if err != nil {
		return nil, listError("list mutes", err)
	}
	names := map[string]string{}
	out := &AlertMutesPage{Mutes: make([]AlertMuteView, len(rows)), NextCursor: next}
	for i, m := range rows {
		out.Mutes[i] = s.alertMuteView(ctx, m, names)
	}
	return out, nil
}

func (s *Service) alertMuteView(ctx context.Context, m *storage.AlertMute, names map[string]string) AlertMuteView {
	return AlertMuteView{
		ID: m.ID, HostID: m.HostID, Hostname: m.Hostname, Tag: m.Tag,
		RuleID: m.RuleID, RuleName: m.RuleName, RuleKind: m.RuleKind, DefaultName: m.RuleKind != "" && alerts.DefaultName(m.RuleKind, m.RuleName),
		StartsAtMs: m.StartsAt, EndsAtMs: m.EndsAt, Reason: m.Reason, CreatedAtMs: m.CreatedAt,
		CreatedBy: m.CreatedBy, CreatedByName: s.username(ctx, m.CreatedBy, names),
		EndedBy: m.EndedBy, EndedByName: s.username(ctx, m.EndedBy, names),
	}
}

// newAlertMute checks req and returns the mute that it asks for.
func (s *Service) newAlertMute(ctx context.Context, c *Call, req *CreateAlertMuteRequest, now time.Time) (*storage.AlertMute, error) {
	m := &storage.AlertMute{
		ProjectID: c.Resource.ProjectID, HostID: req.HostID, RuleID: req.RuleID, Reason: strings.TrimSpace(req.Reason), CreatedBy: c.Caller.UserID,
		StartsAt: max(req.StartsAtMs, now.UnixMilli()), EndsAt: req.EndsAtMs,
	}
	switch {
	case req.HostID != "" && req.Tag != "":
		return nil, Errorf(apierror.CodeInvalidArgument, "give host_id or tag, not both")
	case m.StartsAt > now.Add(maxMuteLength).UnixMilli():
		return nil, Errorf(apierror.CodeInvalidArgument, "a mute may begin 30 days from now at most")
	case len(m.Reason) > maxMuteReasonLen:
		return nil, Errorf(apierror.CodeInvalidArgument, "reason too long (max %d bytes)", maxMuteReasonLen)
	}
	if err := checkMuteEnd(m.StartsAt, m.EndsAt, now); err != nil {
		return nil, err
	}
	scope, err := checkAlertScope(storage.AlertScope{Tag: req.Tag})
	if err != nil {
		return nil, err
	}
	m.Tag = scope.Tag
	if m.HostID != "" {
		if _, err := s.hostByID(ctx, c, m.HostID, m.ProjectID); err != nil {
			return nil, err
		}
	} else if c.visible().Limited() {
		return nil, refuse(fromAuthz(authz.NotForChosenHosts()))
	}
	return m, s.checkMutedRule(ctx, c, m.RuleID)
}

func checkMuteEnd(startsAt, endsAt int64, now time.Time) error {
	if endsAt <= max(startsAt, now.UnixMilli()) {
		return Errorf(apierror.CodeInvalidArgument, "ends_at_ms must be in the future and after the start")
	}
	if endsAt-startsAt > maxMuteLength.Milliseconds() {
		return Errorf(apierror.CodeInvalidArgument, "a mute may last 30 days at most")
	}
	return nil
}

// checkMutedRule makes sure that id, unless it is "", is a rule of the project
// that the caller may see.
func (s *Service) checkMutedRule(ctx context.Context, c *Call, id string) error {
	if id == "" {
		return nil
	}
	r, err := s.db.Alerts().Rule(ctx, id)
	if err == nil && r.ProjectID != c.Resource.ProjectID {
		err = storage.ErrNotFound
	}
	if err != nil {
		return lookupError(err, ObjectAlertRule, "load alert rule")
	}
	return s.alertKindVisible(ctx, c, r.Kind, ObjectAlertRule)
}

func (s *Service) createAlertMute(ctx context.Context, c *Call, req *CreateAlertMuteRequest) (*AlertMuteView, error) {
	now := s.now()
	m, err := s.newAlertMute(ctx, c, req, now)
	if err != nil {
		return nil, err
	}
	err = s.db.Alerts().CreateMute(ctx, m, MaxAlertMutes, now)
	if errors.Is(err, storage.ErrTooManyAlertMutes) {
		return nil, Errorf(apierror.CodeConflict, "the project has %d mutes that are not over, which is the most it may have: end one first", MaxAlertMutes)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create mute", Err: err}
	}
	return s.changedAlertMute(ctx, c, m.ID)
}

// changedAlertMute announces a mute that was stored and returns it.
func (s *Service) changedAlertMute(ctx context.Context, c *Call, id string) (*AlertMuteView, error) {
	m, err := s.db.Alerts().Mute(ctx, id)
	if err != nil {
		return nil, lookupError(err, ObjectAlertMute, "read mute")
	}
	noteMute(c, m)
	s.alertsChanged(c)
	v := s.alertMuteView(ctx, m, map[string]string{})
	return &v, nil
}

// noteMute says in the activity log what m mutes and until when.
func noteMute(c *Call, m *storage.AlertMute) {
	c.setMeta("mute_id", m.ID)
	for name, value := range map[string]string{"host_id": m.HostID, "hostname": m.Hostname, "tag": m.Tag, "rule_id": m.RuleID, "rule": m.RuleName, "reason": m.Reason} {
		if value != "" {
			c.setMeta(name, value)
		}
	}
	c.setMeta("starts_at", time.UnixMilli(m.StartsAt).UTC().Format(time.RFC3339))
	c.setMeta("ends_at", time.UnixMilli(m.EndsAt).UTC().Format(time.RFC3339))
}

// currentMute is the mute of a call that changes it. One whose rule is deleted
// can still be ended.
func (s *Service) currentMute(ctx context.Context, c *Call) (*storage.AlertMute, error) {
	m := c.Object.(*storage.AlertMute)
	if m.RuleKind == "" {
		return m, nil
	}
	return m, s.alertKindVisible(ctx, c, m.RuleKind, ObjectAlertMute)
}

func (s *Service) moveAlertMuteEnd(ctx context.Context, c *Call, req *MoveAlertMuteEndRequest) (*AlertMuteView, error) {
	now := s.now()
	m, err := s.currentMute(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := checkMuteEnd(m.StartsAt, req.EndsAtMs, now); err != nil {
		return nil, err
	}
	if err := muteChanged(s.db.Alerts().MoveMuteEnd(ctx, m.ID, req.EndsAtMs, now)); err != nil {
		return nil, err
	}
	return s.changedAlertMute(ctx, c, m.ID)
}

func (s *Service) endAlertMute(ctx context.Context, c *Call, _ *AlertMuteRequest) (*Done, error) {
	m, err := s.currentMute(ctx, c)
	if err != nil {
		return nil, err
	}
	noteMute(c, m)
	if err := muteChanged(s.db.Alerts().EndMute(ctx, m.ID, c.Caller.UserID, s.now())); err != nil {
		return nil, err
	}
	s.alertsChanged(c)
	return &Done{}, nil
}

func muteChanged(err error) error {
	if errors.Is(err, storage.ErrNotFound) {
		return Errorf(apierror.CodeConflict, "the mute is over: make another")
	}
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "change mute", Err: err}
	}
	return nil
}

// addMuted says until when the alerts that are not over are muted.
func (s *Service) addMuted(ctx context.Context, views []AlertView) error {
	var ids []string
	for _, v := range views {
		if v.State != storage.AlertResolved {
			ids = append(ids, v.ID)
		}
	}
	until, err := s.db.Alerts().MutedUntil(ctx, ids, s.now())
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read mutes", Err: err}
	}
	for i := range views {
		views[i].MutedUntilMs = until[views[i].ID]
	}
	return nil
}
