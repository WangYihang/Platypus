package operations

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Who takes care of an alert, and what people write about it.

const (
	// MaxAlertComments is how many comments an alert may have.
	MaxAlertComments = 100
	// maxAlertComment is how many characters one may have.
	maxAlertComment = 2_000
)

// AlertCommentView is a comment as the API shows it.
type AlertCommentView struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
	// UserName is absent when the user is deleted.
	UserName    string `json:"user_name,omitempty"`
	Body        string `json:"body"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

// AlertLastTime is an earlier alert of the same rule about the same thing.
type AlertLastTime struct {
	ID           string `json:"id"`
	OpenedAtMs   int64  `json:"opened_at_ms"`
	LastSeenAtMs int64  `json:"last_seen_at_ms"`
	// FinishedAtMs is absent while it is not over.
	FinishedAtMs int64              `json:"finished_at_ms,omitempty"`
	TakenBy      string             `json:"taken_by,omitempty"`
	TakenByName  string             `json:"taken_by_name,omitempty"`
	Comments     []AlertCommentView `json:"comments"`
}

// TakeAlertsRequest gives alerts to the caller.
type TakeAlertsRequest struct {
	Project string `json:"-"`
	// IDs are 1 to 200 alert ids.
	IDs []string `json:"ids" example:"0197a1c3-5b7e-7c1a-9f55-3a1d2f0c9b21"`
	// TakeOver takes also those that somebody else has.
	TakeOver bool `json:"take_over,omitempty"`
}

func (r *TakeAlertsRequest) scope() Scope { return Scope{Project: r.Project} }

// TakenAlerts is how many alerts the caller has now and had not before.
type TakenAlerts struct {
	Taken int `json:"taken"`
	// Others are those that somebody else has. They stayed as they are.
	Others []AlertHolder `json:"others"`
}

// AlertHolder says who works on an alert.
type AlertHolder struct {
	ID      string `json:"id"`
	TakenBy string `json:"taken_by"`
	// TakenByName is absent when the user is deleted.
	TakenByName string `json:"taken_by_name,omitempty"`
}

// ReleaseAlertsRequest gives alerts of the caller back.
type ReleaseAlertsRequest struct {
	Project string `json:"-"`
	// IDs are 1 to 200 alert ids.
	IDs []string `json:"ids" example:"0197a1c3-5b7e-7c1a-9f55-3a1d2f0c9b21"`
}

func (r *ReleaseAlertsRequest) scope() Scope { return Scope{Project: r.Project} }

// ReleasedAlerts is how many alerts the caller had and nobody has now.
type ReleasedAlerts struct {
	Released int `json:"released"`
}

// CommentAlertRequest writes about an alert.
type CommentAlertRequest struct {
	Project string `json:"-"`
	ID      string `json:"-"`
	// Body is plain text of at most 2,000 characters.
	Body string `json:"body" example:"logrotate had not run since yesterday; ran it by hand."`
}

func (r *CommentAlertRequest) scope() Scope { return alertScope(r.Project, r.ID) }

// DeleteAlertCommentRequest names a comment of an alert.
type DeleteAlertCommentRequest struct{ Project, ID, CommentID string }

func (r *DeleteAlertCommentRequest) scope() Scope { return alertScope(r.Project, r.ID) }

func alertScope(project, id string) Scope {
	return Scope{Project: project, Object: &ObjectRef{Kind: ObjectAlert, ID: id}}
}

func (s *Service) registerAlertPeople() {
	spec := func(name, action string, effect SideEffect, reach ReachRule) Spec {
		return Spec{Name: name, Action: authz.AlertsAck, Reach: reach, SideEffect: effect, Audit: &AuditSpec{
			Category: storage.CategoryAdmin, Action: action, Target: TargetProject,
		}}
	}
	s.TakeAlerts = define(s, spec("take_alerts", "alert.take", Additive, ReachFiltered), s.takeAlerts)
	s.ReleaseAlerts = define(s, spec("release_alerts", "alert.release", Additive, ReachFiltered), s.releaseAlerts)
	s.CommentAlert = define(s, spec("comment_alert", "alert.comment", Additive, ReachHost), s.commentAlert)
	s.DeleteAlertComment = define(s, spec("delete_alert_comment", "alert.comment.delete", Destructive, ReachHost), s.deleteAlertComment)
}

// changeAlerts checks ids and the kinds the caller may read, and has change do
// its work on them.
func (s *Service) changeAlerts(ctx context.Context, c *Call, ids []string, what string, change func(kinds, ids []string) error) error {
	ids = distinct(ids, func(id string) string { return id })
	if len(ids) == 0 || len(ids) > MaxAcknowledge {
		return Errorf(apierror.CodeInvalidArgument, "ids must name 1 to %d alerts", MaxAcknowledge)
	}
	c.setMeta("alert_ids", ids)
	kinds, err := s.visibleAlertKinds(ctx, c)
	if err != nil {
		return err
	}
	if err := change(kinds, ids); errors.Is(err, storage.ErrNotFound) {
		return Errorf(apierror.CodeNotFound, "alert not found: nothing was changed, because an id names no alert of this project")
	} else if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: what, Err: err}
	}
	s.alertsChanged(c)
	return nil
}

func (s *Service) takeAlerts(ctx context.Context, c *Call, req *TakeAlertsRequest) (*TakenAlerts, error) {
	out := &TakenAlerts{Others: []AlertHolder{}}
	var others []storage.AlertHolder
	err := s.changeAlerts(ctx, c, req.IDs, "take alerts", func(kinds, ids []string) (err error) {
		out.Taken, others, err = s.db.Alerts().Take(ctx, c.visible(), c.Resource.ProjectID, kinds, ids, c.Caller.UserID, req.TakeOver, s.now())
		return err
	})
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, h := range others {
		out.Others = append(out.Others, AlertHolder{ID: h.ID, TakenBy: h.TakenBy, TakenByName: s.username(ctx, h.TakenBy, names)})
	}
	c.setMeta("taken", out.Taken)
	c.setMeta("take_over", req.TakeOver)
	return out, nil
}

func (s *Service) releaseAlerts(ctx context.Context, c *Call, req *ReleaseAlertsRequest) (*ReleasedAlerts, error) {
	out := &ReleasedAlerts{}
	err := s.changeAlerts(ctx, c, req.IDs, "give alerts back", func(kinds, ids []string) (err error) {
		out.Released, err = s.db.Alerts().Release(ctx, c.visible(), c.Resource.ProjectID, kinds, ids, c.Caller.UserID, s.now())
		return err
	})
	if err != nil {
		return nil, err
	}
	c.setMeta("released", out.Released)
	return out, nil
}

// alertOfCall is the alert that a call names, if the caller may read its kind.
func (s *Service) alertOfCall(ctx context.Context, c *Call) (*storage.Alert, error) {
	a := c.Object.(*storage.Alert)
	c.setMeta("alert_id", a.ID)
	return a, s.alertKindVisible(ctx, c, a.Kind, ObjectAlert)
}

func (s *Service) commentAlert(ctx context.Context, c *Call, req *CommentAlertRequest) (*AlertCommentView, error) {
	a, err := s.alertOfCall(ctx, c)
	if err != nil {
		return nil, err
	}
	comment := &storage.AlertComment{AlertID: a.ID, UserID: c.Caller.UserID, Body: strings.TrimSpace(req.Body)}
	if n := utf8.RuneCountInString(comment.Body); n == 0 || n > maxAlertComment {
		return nil, Errorf(apierror.CodeInvalidArgument, "a comment has 1 to %d characters", maxAlertComment)
	}
	err = s.db.Alerts().AddComment(ctx, comment, MaxAlertComments, s.now())
	if errors.Is(err, storage.ErrTooManyComments) {
		return nil, Errorf(apierror.CodeConflict, "the alert has %d comments, which is the most it may have", MaxAlertComments)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store comment", Err: err}
	}
	c.setMeta("comment_id", comment.ID)
	s.alertsChanged(c)
	return &s.alertComments(ctx, []storage.AlertComment{*comment}, map[string]string{})[0], nil
}

func (s *Service) deleteAlertComment(ctx context.Context, c *Call, req *DeleteAlertCommentRequest) (*Done, error) {
	a, err := s.alertOfCall(ctx, c)
	if err != nil {
		return nil, err
	}
	comment, err := s.db.Alerts().Comment(ctx, a.ID, req.CommentID)
	if err != nil {
		return nil, lookupError(err, "comment", "load comment")
	}
	c.setMeta("comment_id", comment.ID)
	c.setMeta("comment_by", comment.UserID)
	if comment.UserID != c.Caller.UserID {
		if ok, err := s.allowed(ctx, c, authz.AlertsManage); err != nil {
			return nil, err
		} else if !ok {
			return nil, Errorf(apierror.CodeForbidden, "deleting the comment of somebody else needs %s", authz.AlertsManage)
		}
	}
	if err := s.db.Alerts().DeleteComment(ctx, comment.ID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete comment", Err: err}
	}
	s.alertsChanged(c)
	return &Done{}, nil
}

func (s *Service) alertComments(ctx context.Context, rows []storage.AlertComment, names map[string]string) []AlertCommentView {
	out := make([]AlertCommentView, len(rows))
	for i, r := range rows {
		out[i] = AlertCommentView{ID: r.ID, UserID: r.UserID, UserName: s.username(ctx, r.UserID, names), Body: r.Body, CreatedAtMs: r.CreatedAt}
	}
	return out
}

// addComments adds to v, the view of a, what people wrote about it and about
// the last one before it.
func (s *Service) addComments(ctx context.Context, a *storage.Alert, v *AlertView) error {
	names := map[string]string{}
	repo := s.db.Alerts()
	rows, err := repo.Comments(ctx, a.ID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read comments", Err: err}
	}
	v.Comments, v.CommentsTotal = s.alertComments(ctx, rows, names), len(rows)
	last, err := repo.CommentedBefore(ctx, a)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err == nil {
		rows, err = repo.Comments(ctx, last.ID)
	}
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read the comments of last time", Err: err}
	}
	v.LastTime = &AlertLastTime{
		ID: last.ID, OpenedAtMs: last.OpenedAt, LastSeenAtMs: last.LastSeenAt, FinishedAtMs: last.FinishedAt,
		TakenBy: last.TakenBy, TakenByName: s.username(ctx, last.TakenBy, names), Comments: s.alertComments(ctx, rows, names),
	}
	return nil
}

// addCommentCounts says how many comments the alerts of a list have.
func (s *Service) addCommentCounts(ctx context.Context, views []AlertView) error {
	ids := make([]string, len(views))
	for i, v := range views {
		ids[i] = v.ID
	}
	counts, err := s.db.Alerts().CommentCounts(ctx, ids)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "count comments", Err: err}
	}
	for i := range views {
		views[i].CommentsTotal = counts[views[i].ID]
	}
	return nil
}
