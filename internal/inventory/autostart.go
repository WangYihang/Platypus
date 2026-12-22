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
	"github.com/WangYihang/Platypus/internal/storage"
)

// The autostart collector (#443), for Linux only.
const (
	AutostartPluginID = "com.platypus.sys-autostart-linux"
	autostartMethod   = "collect_autostart"
)

var autostartPlugins = map[string]string{"": AutostartPluginID}

// autostartLimits bound one collection. Whatever they leave out is named
// in the snapshot (Audit.Incomplete).
type autostartLimits struct {
	entries int
	// perUser is for a user's own files, so one user cannot use up
	// entries.
	perUser  int
	warnings int
	// bytes bounds the entries as the collector sent them.
	bytes int
	pages int
	// budget is when no further page is asked for, which leaves the last
	// one its time under Timeout.
	budget time.Duration
}

var defaultAutostartLimits = autostartLimits{
	entries: 20_000, perUser: 2000, warnings: 2000, bytes: 32 << 20, pages: 400, budget: 75 * time.Second,
}

const (
	autostartPageMaxItems = 1000
	// autostartMaxUsers names are kept for the filter.
	autostartMaxUsers = 1000
)

type autostartPage struct {
	Items        []json.RawMessage `json:"items"`
	NextCursor   string            `json:"next_cursor"`
	Done         bool              `json:"done"`
	Truncated    bool              `json:"truncated"`
	OwnerMissing bool              `json:"owner_missing"`
}

type autostartState struct {
	audit   *autostart.Audit
	entries []*storage.AutostartEntry
	limits  autostartLimits
	// seen are the items so far: a file that changes between two pages
	// is read again from its start.
	seen    map[string]bool
	perUser map[string]int
	bytes   int
	// dropped counts what a limit left out, by reason.
	dropped map[string]int
}

func (s *autostartState) incomplete(reason string) {
	s.audit.Incomplete = true
	s.audit.IncompleteReasons = appendNotes(s.audit.IncompleteReasons, []string{reason}, 1000)
}

func (s *autostartState) addPage(pg *autostartPage) error {
	s.audit.OwnersMissing = s.audit.OwnersMissing || pg.OwnerMissing
	if pg.Truncated {
		s.incomplete("the collector left out entries that do not fit a page, see the warnings")
	}
	for _, raw := range pg.Items {
		if s.seen[string(raw)] {
			continue
		}
		s.seen[string(raw)] = true
		if err := s.addItem(raw); err != nil {
			return fmt.Errorf("decode %s item: %w", autostartMethod, err)
		}
	}
	return nil
}

func (s *autostartState) addItem(raw json.RawMessage) error {
	var head struct {
		Item  string `json:"item"`
		Name  string `json:"name"`
		Value int64  `json:"value"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return err
	}
	switch head.Item {
	case "entry":
		return s.addEntry(raw)
	case "count":
		s.audit.Counts[head.Name] += head.Value
		return nil
	case "warning":
		if len(s.audit.Warnings) >= s.limits.warnings {
			s.dropped[fmt.Sprintf("warnings left out, over %d", s.limits.warnings)]++
			return nil
		}
		return appendItem(raw, &s.audit.Warnings)
	}
	s.incomplete("the collector returned " + head.Item + " items, which this server does not know")
	return nil
}

func (s *autostartState) addEntry(raw json.RawMessage) error {
	e := &storage.AutostartEntry{}
	if err := json.Unmarshal(raw, e); err != nil {
		return err
	}
	switch {
	case e.Scope == "user" && s.perUser[e.User] >= s.limits.perUser:
		s.dropped[fmt.Sprintf("entries of %q left out, over %d for one user", e.User, s.limits.perUser)]++
		return nil
	case len(s.entries) >= s.limits.entries:
		s.dropped[fmt.Sprintf("entries left out, over %d on the host", s.limits.entries)]++
		return nil
	case s.bytes+len(raw) > s.limits.bytes:
		s.dropped[fmt.Sprintf("entries left out, over %d MiB on the host", s.limits.bytes>>20)]++
		return nil
	}
	if e.Scope == "user" {
		s.perUser[e.User]++
	}
	s.bytes += len(raw)
	autostart.Judge(e)
	s.audit.Kinds[e.Kind]++
	s.entries = append(s.entries, e)
	return nil
}

// finish sums up what was collected.
func (s *autostartState) finish() {
	for _, reason := range slices.Sorted(maps.Keys(s.dropped)) {
		s.incomplete(fmt.Sprintf("%d %s", s.dropped[reason], reason))
	}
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
			CollectedAtUnix: time.Now().UTC().Unix(), RulesVersion: autostart.RulesVersion,
			Kinds: map[string]int{}, Counts: map[string]int64{}, Warnings: []autostart.Warning{},
		},
		limits: limits, seen: map[string]bool{}, perUser: map[string]int{}, dropped: map[string]int{},
	}
	pluginID := pluginForOS(autostartPlugins, host.OS)
	stopped, err := walkPages("", limits.pages, limits.budget, func(cursor string) (string, bool, error) {
		var pg autostartPage
		req := map[string]any{"cursor": cursor, "max_items": autostartPageMaxItems, "max_bytes": pageMaxBytes}
		if err := CallPluginJSON(ctx, svc, host.AgentID, pluginID, autostartMethod, req, &pg); err != nil {
			return "", false, err
		}
		return pg.NextCursor, pg.Done, s.addPage(&pg)
	})
	if err != nil {
		return nil, err
	}
	if stopped != "" {
		last := "before the first entry"
		if n := len(s.entries); n > 0 {
			last = "after " + s.entries[n-1].Path
		}
		s.incomplete(fmt.Sprintf("%s: what comes %s is missing", stopped, last))
	}
	s.finish()
	return s.audit, saveAutostart(ctx, db, host, s.audit, s.entries)
}

func saveAutostart(
	ctx context.Context, db *storage.DB, host *storage.Host, audit *autostart.Audit, entries []*storage.AutostartEntry,
) error {
	payload, err := json.Marshal(audit)
	if err != nil {
		return fmt.Errorf("marshal autostart: %w", err)
	}
	undated := *audit
	undated.CollectedAtUnix = 0
	return db.Autostart().Save(ctx, &storage.HostSnapshot{
		HostID: host.ID, ProjectID: host.ProjectID, CollectedAtUnix: audit.CollectedAtUnix, UpdatedAtUnix: time.Now().UTC().Unix(),
		Payload: payload, ContentHash: contentHash(&undated),
	}, entries, autostart.Evaluate(entries))
}

// autostartStatusWarnings are the collection's notes for the status, what
// is missing first.
func autostartStatusWarnings(a *autostart.Audit) []string {
	if a == nil {
		return nil
	}
	out := append([]string{}, a.IncompleteReasons...)
	for _, w := range a.Warnings {
		out = append(out, w.String())
	}
	return statusWarnings(out, "see Autostart")
}
