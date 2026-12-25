package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Access to a project that ends by itself. The queries of storage end it at
// that moment; what is here only checks a new end, and clears up afterwards.

// memberEndsTick is how soon after the end the row goes and tunnels close.
const memberEndsTick = 5 * time.Second

// checkMembership refuses an end that checkEnd does, and an end or a limit to
// chosen hosts for an administrator where no other has neither.
func (s *Service) checkMembership(ctx context.Context, m storage.Membership) error {
	if m.EndsAt.IsZero() && len(m.Hosts) == 0 {
		return nil
	}
	if err := s.checkEnd(ctx, m.EndsAt); err != nil {
		return err
	}
	admin, err := s.db.Roles().HasPermission(ctx, string(m.Role), string(authz.ProjectsSettings))
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "role lookup", Err: err}
	}
	if !admin {
		return nil
	}
	lasting, err := s.db.Projects().HasLastingAdmin(ctx, m.ProjectID, string(authz.ProjectsSettings))
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "member lookup", Err: err}
	}
	if !lasting {
		return errNoLastingAdmin()
	}
	return nil
}

// checkEnd refuses an end that has passed, or that an older server would ignore.
func (s *Service) checkEnd(ctx context.Context, end time.Time) error {
	if end.IsZero() {
		return nil
	}
	if !end.After(s.now()) {
		return Errorf(apierror.CodeInvalidArgument, "the end of the access has passed already")
	}
	if end.UTC().Year() > 9999 { // JSON has no such time, so no list with it could be answered
		return Errorf(apierror.CodeInvalidArgument, "the end of the access is too far away")
	}
	if !s.db.FormatReady(ctx, storage.FormatMemberEnds) {
		return Errorf(apierror.CodeConflict, "a server of an older version is still running: try again after the upgrade")
	}
	return nil
}

func errNoLastingAdmin() error {
	return Errorf(apierror.CodeConflict, "a project must keep at least one admin whose access has no end and is not limited to chosen hosts")
}

// RunMemberEnds clears up after memberships that have ended, until ctx ends.
// It is for the leader; a second one at the same time records none twice.
func (s *Service) RunMemberEnds(ctx context.Context) {
	t := time.NewTicker(memberEndsTick)
	defer t.Stop()
	for {
		err := log.Guard("the ends of memberships", func() error { return s.ClearEndedMembers(ctx) })
		if err != nil && ctx.Err() == nil {
			log.L.WarnContext(ctx, "members.end_failed", "error", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ClearEndedMembers deletes the memberships that have ended, records each, and
// has tunnels checked at once. All else asks for the membership by itself.
func (s *Service) ClearEndedMembers(ctx context.Context) error {
	ended, err := s.db.Projects().DeleteEnded(ctx)
	if err != nil || len(ended) == 0 {
		return err
	}
	s.tunnels.Recheck()
	ids := make([]string, len(ended))
	for i, m := range ended {
		ids[i] = m.UserID
	}
	names, err := s.db.Users().Names(ctx, ids)
	for _, m := range ended {
		activity.RecordWithContext(ctx, activity.Input{
			ProjectID: &m.ProjectID, ActorType: storage.ActorTypeSystem, ActorUser: "system:member-ends",
			Category: storage.CategoryProject, Action: "project.member_end",
			TargetType: "user", TargetID: m.UserID, TargetLabel: names[m.UserID], Outcome: storage.OutcomeSuccess,
			Meta: map[string]any{"role": m.Role, "ends_at": m.EndsAt.Format(time.RFC3339)},
		})
	}
	return err
}
