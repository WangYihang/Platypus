package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The marketplace index: the server's cached copy of the plugin index,
// which every authenticated user may browse, and its refresh, which
// fetches the index anew for the whole server (a global admin's).

// MarketplaceIndex is the catalog cache (*plugin.Catalog).
type MarketplaceIndex interface {
	Configured() bool
	// Official says whether the official index can be turned on, and
	// whether it is.
	Official() (available, used bool)
	Search(ctx context.Context, q string) ([]corepkg.PluginRow, error)
	Versions(ctx context.Context, pluginID string) ([]corepkg.PluginRow, error)
	// Withdrawn are the withdrawn versions of a plugin, with the reasons.
	Withdrawn(ctx context.Context, pluginID string) (map[string]string, error)
	LastRefresh(ctx context.Context) (corepkg.RefreshStatus, bool, error)
	Refresh(ctx context.Context) (int, error)
}

// SearchMarketplaceRequest filters the index by a substring of the
// plugin's display name, id or description; empty lists everything.
type SearchMarketplaceRequest struct {
	Query string `json:"query,omitempty"`
}

func (r *SearchMarketplaceRequest) scope() Scope { return Scope{} }

// MarketplaceVersionsRequest lists one plugin's versions.
type MarketplaceVersionsRequest struct {
	PluginID string `json:"plugin_id"`
}

func (r *MarketplaceVersionsRequest) scope() Scope { return Scope{} }

// MarketplaceRows are index rows.
type MarketplaceRows struct {
	Rows []corepkg.PluginRow `json:"rows"`
}

// MarketplaceStatusRequest reads the last refresh.
type MarketplaceStatusRequest struct{}

func (r *MarketplaceStatusRequest) scope() Scope { return Scope{} }

// MarketplaceStatus is the last refresh; Synced is false before the
// first one. Configured is false while the server has no index to fetch.
// Official says that it is the official one, OfficialAvailable that an admin
// can turn that on (settings.KeyPluginsOfficialIndex).
type MarketplaceStatus struct {
	Configured        bool                  `json:"configured"`
	Official          bool                  `json:"official"`
	OfficialAvailable bool                  `json:"official_available"`
	Status            corepkg.RefreshStatus `json:"status"`
	Synced            bool                  `json:"synced"`
}

// RefreshMarketplaceRequest fetches the index anew.
type RefreshMarketplaceRequest struct{}

func (r *RefreshMarketplaceRequest) scope() Scope { return Scope{Global: true} }

// MarketplaceRefreshed is the number of plugins the index lists.
type MarketplaceRefreshed struct {
	Count int `json:"plugin_count"`
}

func (s *Service) registerMarketplace() {
	s.SearchMarketplace = define(s, Spec{Name: "search_marketplace", Action: authz.Authenticated, Reach: ReachNoHosts}, s.searchMarketplace)
	s.MarketplaceVersions = define(s, Spec{Name: "marketplace_versions", Action: authz.Authenticated, Reach: ReachNoHosts}, s.marketplaceVersions)
	s.MarketplaceStatus = define(s, Spec{Name: "marketplace_status", Action: authz.Authenticated, Reach: ReachNoHosts}, s.marketplaceStatus)
	s.RefreshMarketplace = define(s, Spec{
		Name: "refresh_marketplace", Action: authz.PluginsManage, Reach: ReachRefused, SideEffect: Additive,
		Audit: &AuditSpec{Category: storage.CategoryServer, Action: "marketplace.refresh"},
	}, s.refreshMarketplace)
}

func (s *Service) marketplace() (MarketplaceIndex, error) {
	if s.market == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "marketplace catalog not configured on this server")
	}
	return s.market, nil
}

func (s *Service) searchMarketplace(ctx context.Context, _ *Call, req *SearchMarketplaceRequest) (*MarketplaceRows, error) {
	m, err := s.marketplace()
	if err != nil {
		return nil, err
	}
	rows, err := m.Search(ctx, req.Query)
	return marketRows(rows, err)
}

func (s *Service) marketplaceVersions(ctx context.Context, _ *Call, req *MarketplaceVersionsRequest) (*MarketplaceRows, error) {
	m, err := s.marketplace()
	if err != nil {
		return nil, err
	}
	rows, err := m.Versions(ctx, req.PluginID)
	return marketRows(rows, err)
}

func marketRows(rows []corepkg.PluginRow, err error) (*MarketplaceRows, error) {
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the plugin catalog", Err: err}
	}
	if rows == nil {
		rows = []corepkg.PluginRow{}
	}
	return &MarketplaceRows{Rows: rows}, nil
}

func (s *Service) marketplaceStatus(ctx context.Context, _ *Call, _ *MarketplaceStatusRequest) (*MarketplaceStatus, error) {
	m, err := s.marketplace()
	if err != nil {
		return nil, err
	}
	rs, ok, err := m.LastRefresh(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the plugin catalog", Err: err}
	}
	available, used := m.Official()
	return &MarketplaceStatus{Configured: m.Configured(), Official: used, OfficialAvailable: available, Status: rs, Synced: ok}, nil
}

func (s *Service) refreshMarketplace(ctx context.Context, c *Call, _ *RefreshMarketplaceRequest) (*MarketplaceRefreshed, error) {
	m, err := s.marketplace()
	if err != nil {
		return nil, err
	}
	// It goes on when the caller leaves, and has a time limit of its own.
	n, err := m.Refresh(context.WithoutCancel(ctx))
	if errors.Is(err, corepkg.ErrStore) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: corepkg.ErrStore.Error(), Err: err}
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeUpstream, Msg: err.Error(), Err: err}
	}
	c.setMeta("plugin_count", n)
	return &MarketplaceRefreshed{Count: n}, nil
}
