package operations

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Nobody has a channel tell what they may not read: not when they switch it on,
// and not when they change where the channel sends to.

// aboutHosts are for messages about hosts and for the weekly summary.
var aboutHosts = []authz.Action{authz.HostsRead, authz.InventoryRead}

// settingNeeds are for the settings that have messages say more.
var settingNeeds = map[string][]authz.Action{
	alerts.SettingHostDetails:  {authz.HostsRead},
	alerts.SettingAddresses:    {authz.HostsRead},
	alerts.SettingNote:         {authz.HostsRead},
	alerts.SettingPeople:       {authz.ActivityRead},
	alerts.SettingWeeklyReport: aboutHosts,
}

func eventNeeds(event string) authz.Action {
	switch event {
	case storage.EventEnrollmentTokenCreated:
		return authz.HostsEnroll
	case storage.EventInspectionEnded: // it counts the results of every check
		return authz.InventoryRead
	case storage.EventServerDiskLow: // who has a channel of the server manages the server
		return ""
	}
	return authz.ActivityRead
}

// tellsOf is what a channel may tell: of its project, or of all of them.
func tellsOf(c *Call) authz.Resource {
	if c.Resource.Server {
		return authz.Resource{Global: true}
	}
	return c.Resource
}

// missing returns those of needs that the caller has not, for all that the
// channel tells of.
func (s *Service) missing(ctx context.Context, c *Call, needs []authz.Action) ([]string, error) {
	var out []string
	for _, n := range needs {
		if n == "" {
			continue
		}
		may, err := s.authz.Authorize(ctx, &c.Caller.Principal, n, tellsOf(c))
		if _, denied := errors.AsType[*authz.Denied](err); denied {
			out = append(out, string(n))
			continue
		}
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
		}
		if may.Hosts.Limited() { // a channel tells of all hosts
			return nil, fromAuthz(authz.NotForChosenHosts())
		}
	}
	return out, nil
}

// mayTell refuses a caller who may not read what a channel is to be told.
func (s *Service) mayTell(ctx context.Context, c *Call, what string, needs ...authz.Action) error {
	missing, err := s.missing(ctx, c, needs)
	if err == nil && len(missing) > 0 {
		err = Errorf(apierror.CodeForbidden, "missing %s, which %s needs", strings.Join(missing, ", "), what)
	}
	return err
}

// mayMove refuses a new address for w, as it is after the change f, to a caller
// who may not read all that would go there.
func (s *Service) mayMove(ctx context.Context, c *Call, f *AlertChannelFields, w *storage.AlertChannel) error {
	if len(f.Settings) == 0 {
		return nil
	}
	stored, err := s.db.Alerts().ChannelSettings(ctx, w.ID)
	if err != nil && !errors.Is(err, storage.ErrChannelSettings) {
		return &Error{Kind: apierror.CodeInternal, Msg: "read the settings of a channel", Err: err}
	}
	if !alerts.AddressChanged(stored, f.Settings) {
		return nil
	}
	unsent, err := s.db.Alerts().Unsent(ctx, w.ID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read the messages of a channel", Err: err}
	}
	missing, err := s.missing(ctx, c, needsOf(f, w, unsent))
	if err == nil && len(missing) > 0 {
		err = Errorf(apierror.CodeForbidden, "the address of the channel cannot be changed: it tells, or has messages that did not arrive, of what you may not read (missing %s)", strings.Join(missing, ", "))
	}
	return err
}

// needsOf is what the caller needs to read all that w tells, on or off, and
// what it could still send again.
func needsOf(f *AlertChannelFields, w *storage.AlertChannel, unsent storage.UnsentMessages) []authz.Action {
	var needs []authz.Action
	if w.LeastSeverity != "" || unsent.Alerts {
		needs = append(needs, authz.AlertsManage)
	}
	if w.HostEvents || w.Summary.Every != "" || unsent.Hosts || unsent.Summary {
		needs = append(needs, aboutHosts...)
	}
	for _, event := range slices.Concat(w.Events, unsent.Events) {
		needs = append(needs, eventNeeds(event))
	}
	for name, n := range settingNeeds {
		on := slices.Contains(w.Settings, name)
		if value, changed := f.Settings[name]; changed {
			on = value != ""
		}
		if on {
			needs = append(needs, n...)
		}
	}
	slices.Sort(needs)
	return slices.Compact(needs)
}
