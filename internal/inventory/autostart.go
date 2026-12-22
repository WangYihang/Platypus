package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/autostart"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The autostart collector (#443), for Linux only.
const (
	AutostartPluginID = "com.platypus.sys-autostart-linux"
	autostartMethod   = "collect_autostart"
)

var autostartPlugins = map[string]string{"": AutostartPluginID}

// autostartLimits bound one collection.
type autostartLimits struct {
	gatherLimits
	entries int
	// perUser is for a user's own files, so one user cannot use up
	// entries.
	perUser int
}

var defaultAutostartLimits = autostartLimits{gatherLimits: defaultGatherLimits, entries: 20_000, perUser: 2000}

// autostartMaxUsers names are kept for the filter.
const autostartMaxUsers = 1000

type autostartState struct {
	gathered
	audit   *autostart.Audit
	entries []*storage.AutostartEntry
	limits  autostartLimits
	perUser map[string]int
}

func (s *autostartState) addItem(item string, raw json.RawMessage) error {
	switch item {
	case "entry":
		return s.addEntry(raw)
	case "count":
		var count struct {
			Name  string `json:"name"`
			Value int64  `json:"value"`
		}
		err := json.Unmarshal(raw, &count)
		s.audit.Counts[count.Name] += count.Value
		return err
	}
	s.unknown(item)
	return nil
}

func (s *autostartState) addEntry(raw json.RawMessage) error {
	e := &storage.AutostartEntry{}
	if err := json.Unmarshal(raw, e); err != nil {
		return err
	}
	switch {
	case e.Scope == "user" && s.perUser[e.User] >= s.limits.perUser:
		s.drop(fmt.Sprintf("entries of %q left out, over %d for one user", e.User, s.limits.perUser))
		return nil
	case len(s.entries) >= s.limits.entries:
		s.drop(fmt.Sprintf("entries left out, over %d on the host", s.limits.entries))
		return nil
	case !s.fits(raw):
		return nil
	}
	if e.Scope == "user" {
		s.perUser[e.User]++
	}
	s.last = e.Path
	autostart.Judge(e)
	s.audit.Kinds[e.Kind]++
	s.entries = append(s.entries, e)
	return nil
}

// finish sums up what was collected.
func (s *autostartState) finish() {
	users := map[string]bool{}
	for _, e := range s.entries {
		if e.User != "" {
			users[e.User] = true
		}
	}
	names := slices.Sorted(maps.Keys(users))
	s.audit.Users = append([]string{}, names[:min(len(names), autostartMaxUsers)]...)
	s.audit.EntriesTotal = len(s.entries)
	s.audit.EntriesDigest = contentHash(s.entries)
}

// CollectAutostart collects what starts by itself on the host and stores
// it with its findings. Commands are stored as they are: what a caller
// sees is decided on reading. A call that fails leaves the previous
// collection in place; a limit that is reached saves what there is,
// marked incomplete.
func CollectAutostart(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*autostart.Audit, error) {
	return collectAutostart(ctx, svc, db, host, defaultAutostartLimits)
}

func collectAutostart(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, limits autostartLimits,
) (*autostart.Audit, error) {
	if host == nil || host.AgentID == "" {
		return nil, ErrNoAgent
	}
	s := &autostartState{
		audit: &autostart.Audit{
			Coverage:     hostaudit.Coverage{CollectedAtUnix: time.Now().UTC().Unix(), Warnings: []hostaudit.Warning{}},
			RulesVersion: autostart.RulesVersion, Kinds: map[string]int{}, Counts: map[string]int64{},
		},
		limits: limits, perUser: map[string]int{},
	}
	s.gathered = gathered{cover: &s.audit.Coverage, limits: limits.gatherLimits, what: "entries", add: s.addItem}
	err := s.gather(ctx, svc, host.AgentID, pluginForOS(autostartPlugins, host.OS), autostartMethod, func(page json.RawMessage) error {
		var extra struct {
			OwnerMissing bool `json:"owner_missing"`
		}
		err := json.Unmarshal(page, &extra)
		s.audit.OwnersMissing = s.audit.OwnersMissing || extra.OwnerMissing
		return err
	})
	if err != nil {
		return nil, err
	}
	s.finish()
	undated := *s.audit
	undated.CollectedAtUnix = 0
	snap, err := auditSnapshot(host, s.audit.CollectedAtUnix, s.audit, &undated)
	if err != nil {
		return nil, err
	}
	return s.audit, db.Autostart().Save(ctx, snap, s.entries, autostart.Evaluate(s.entries))
}

func autostartStatusWarnings(a *autostart.Audit) []string {
	if a == nil {
		return nil
	}
	return statusWarnings(a.Notes(), "see Autostart")
}
