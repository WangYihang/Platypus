package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Available plugin updates, read from the installed-plugin snapshot, the
// marketplace index and the server's own plugins: per plugin and publisher key,
// the versions a project's hosts run, the newest version the index
// lists signed by the same key, and how many hosts run an older one.
// A version signed by another key is never offered as an update.

// PluginUpdatesRequest asks for one page of a project's plugins.
type PluginUpdatesRequest struct {
	Project string `json:"project" jsonschema:"Project id."`
	ListPage
}

func (r *PluginUpdatesRequest) scope() Scope { return Scope{Project: r.Project} }

// PluginInstalledVersion is how many hosts run one version.
type PluginInstalledVersion struct {
	Version string `json:"version"`
	Hosts   int    `json:"hosts"`
	// WithdrawnReason is set if the plugin index withdrew the version.
	WithdrawnReason string `json:"withdrawn_reason,omitempty"`
}

// PluginUpdate is one plugin, as signed by one key, on a project's
// hosts.
type PluginUpdate struct {
	PluginID       string `json:"plugin_id"`
	PublisherKeyID string `json:"publisher_key_id"`
	// PublisherStatus is system, trusted, marketplace or unknown.
	PublisherStatus string `json:"publisher_status" enums:"system,trusted,marketplace,unknown"`
	// Installed are the versions the hosts run, newest first.
	Installed []PluginInstalledVersion `json:"installed"`
	// LatestVersion is the newest version signed by PublisherKeyID that the
	// marketplace index lists, or that comes with the server for a plugin
	// that not every host has; empty when there is none.
	LatestVersion string `json:"latest_version,omitempty"`
	// HostsBehind is how many hosts run a version older than
	// LatestVersion.
	HostsBehind int `json:"hosts_behind"`
	// OnlineHostsBehind is how many of them are online: the ones an
	// upgrade can reach now.
	OnlineHostsBehind int `json:"online_hosts_behind"`
	// BehindAgentIDs are the agent ids of the hosts behind, at most
	// MaxBulkAgents (one bulk upgrade), in agent id order.
	BehindAgentIDs []string `json:"behind_agent_ids,omitempty"`
	// WithdrawnHosts are the first maxSeenBy hosts with a withdrawn version.
	WithdrawnHosts []HostRef `json:"withdrawn_hosts,omitempty"`
}

// PluginUpdates is one page of a project's plugins, by plugin id.
type PluginUpdates struct {
	Plugins    []PluginUpdate `json:"plugins"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

func (s *Service) pluginUpdates(ctx context.Context, c *Call, req *PluginUpdatesRequest) (*PluginUpdates, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	repo, reach := s.db.HostPlugins(), c.visible()
	ids, next, err := repo.ProjectPluginIDs(ctx, reach, req.Project, page)
	if err != nil {
		return nil, listError("list installed plugins", err)
	}
	counts, err := repo.ProjectPluginVersions(ctx, reach, req.Project, ids, time.Now().Add(-HostOnlineWindow))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count installed plugins", Err: err}
	}
	out := &PluginUpdates{Plugins: []PluginUpdate{}, NextCursor: next}
	keys := publisherStatuses{svc: s, ctx: ctx, known: map[string]storage.PluginPublisher{}}
	for _, group := range groupByPluginKey(counts) {
		u := PluginUpdate{PluginID: group[0].PluginID, PublisherKeyID: group[0].PublisherKeyID}
		if err := s.installedVersions(ctx, reach, req.Project, &u, group); err != nil {
			return nil, err
		}
		slices.SortFunc(u.Installed, func(a, b PluginInstalledVersion) int { return version.Compare(b.Version, a.Version) })
		listed := s.listedVersions(ctx, u.PluginID, u.PublisherKeyID)
		if len(listed) > 0 {
			u.LatestVersion = listed[0]
			if err := s.hostsBehind(ctx, reach, req.Project, &u, group); err != nil {
				return nil, err
			}
		}
		u.PublisherStatus = keys.status(u.PublisherKeyID, len(listed) > 0)
		out.Plugins = append(out.Plugins, u)
	}
	return out, nil
}

// installedVersions sets what u's hosts run, and those that run a withdrawn
// version.
func (s *Service) installedVersions(ctx context.Context, reach storage.HostReach, project string, u *PluginUpdate, group []storage.PluginVersionCount) error {
	reasons := s.WithdrawnVersions(ctx, u.PluginID)
	var withdrawn []string
	for _, v := range group {
		u.Installed = append(u.Installed, PluginInstalledVersion{Version: v.Version, Hosts: v.Hosts, WithdrawnReason: reasons[v.Version]})
		if reasons[v.Version] != "" {
			withdrawn = append(withdrawn, v.Version)
		}
	}
	hosts, err := s.db.HostPlugins().ProjectPluginHosts(ctx, reach, project, u.PluginID, u.PublisherKeyID, withdrawn, maxSeenBy)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "list hosts with a withdrawn version", Err: err}
	}
	for _, h := range hosts {
		u.WithdrawnHosts = append(u.WithdrawnHosts, HostRef{ID: h.ID, Name: h.Name})
	}
	return nil
}

// hostsBehind counts u's hosts that run a version older than
// LatestVersion and names the first MaxBulkAgents of them.
func (s *Service) hostsBehind(ctx context.Context, reach storage.HostReach, project string, u *PluginUpdate, installed []storage.PluginVersionCount) error {
	var older []string
	for _, v := range installed {
		if version.Compare(v.Version, u.LatestVersion) < 0 {
			u.HostsBehind += v.Hosts
			u.OnlineHostsBehind += v.Online
			older = append(older, v.Version)
		}
	}
	if len(older) == 0 {
		return nil
	}
	hosts, err := s.db.HostPlugins().ProjectPluginHosts(ctx, reach, project, u.PluginID, u.PublisherKeyID, older, MaxBulkAgents)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "list hosts behind", Err: err}
	}
	for _, h := range hosts {
		u.BehindAgentIDs = append(u.BehindAgentIDs, h.AgentID)
	}
	return nil
}

// groupByPluginKey splits counts, ordered by plugin and key, into one
// group per plugin and key.
func groupByPluginKey(counts []storage.PluginVersionCount) [][]storage.PluginVersionCount {
	var out [][]storage.PluginVersionCount
	for i, v := range counts {
		if i == 0 || v.PluginID != counts[i-1].PluginID || v.PublisherKeyID != counts[i-1].PublisherKeyID {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], v)
	}
	return out
}

// listedVersions are the versions of pluginID signed by keyID that hosts can
// be upgraded to, newest first (semver order): those of the marketplace index,
// or the one that comes with the server. Hosts get the plugins that all of
// them have by themselves, so those are not listed.
func (s *Service) listedVersions(ctx context.Context, pluginID, keyID string) []string {
	if s.included != nil && keyID == pluginbundle.SystemPublisherKeyID() && ChosenPlugin(pluginID) {
		if v := s.included(pluginID); v != "" {
			return []string{v}
		}
	}
	if s.market == nil || keyID == "" {
		return nil
	}
	rows, err := s.market.Versions(ctx, pluginID)
	if err != nil {
		log.Warn("plugin updates: marketplace versions of %s: %v", pluginID, err)
		return nil
	}
	var out []string
	for _, r := range rows {
		if catalogKeyID(r) == strings.ToLower(keyID) {
			out = append(out, r.Version)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return version.Compare(b, a) })
	return out
}

// WithdrawnVersions are the versions of pluginID that the plugin index
// withdrew, with the reasons.
func (s *Service) WithdrawnVersions(ctx context.Context, pluginID string) map[string]string {
	if s.market == nil {
		return nil
	}
	reasons, err := s.market.Withdrawn(ctx, pluginID)
	if err != nil {
		log.Warn("plugins: withdrawn versions of %s: %v", pluginID, err)
	}
	return reasons
}

// catalogKeyID is the id of the key a catalog row's build is signed
// with, read from the key itself; "" when the row has none.
func catalogKeyID(r corepkg.PluginRow) string {
	if len(r.PublisherPubkey) == 0 {
		return ""
	}
	_, id, err := parsePublisherKey(r.PublisherPubkey)
	if err != nil {
		return ""
	}
	return id
}

// publisherStatuses memoises the stored rows of key ids.
type publisherStatuses struct {
	svc   *Service
	ctx   context.Context
	known map[string]storage.PluginPublisher
}

// status is keyID's status; listed says the marketplace index lists
// the plugin with it.
func (p publisherStatuses) status(keyID string, listed bool) string {
	switch {
	case keyID != "" && keyID == pluginbundle.SystemPublisherKeyID():
		return PublisherSystem
	case keyID == "":
		return PublisherUnknown
	}
	row, ok := p.known[keyID]
	if !ok {
		var err error
		if row, err = p.svc.db.PluginPublishers().Get(p.ctx, keyID); err != nil && !errors.Is(err, storage.ErrNotFound) {
			log.Warn("plugin updates: load publisher key %s: %v", keyID, err)
			return PublisherUnknown
		}
		p.known[keyID] = row
	}
	return keyStatus(row, listed)
}
