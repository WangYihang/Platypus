package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Plugin upgrade and rollback (#475): replace an installed plugin with
// another marketplace version, keeping the host's grant. A rollback is
// an upgrade to an older version. The publisher trust gate applies as
// for an install; a version that widens what the plugin may do (a
// family added, an entry widened, another publisher, or a change the
// agent cannot describe) needs the operator's approval unless the
// system publisher signed it.

// UpgradePluginRequest upgrades (or rolls back) one plugin on a host
// to Version. Resolve fetches the build of PluginID@Version from the
// marketplace once the call is authorized.
type UpgradePluginRequest struct {
	HostTarget
	PluginID string `json:"plugin_id"`
	Version  string `json:"version"`
	// GrantedCapabilities are families to grant beyond the installed
	// grant the new version still requests; granting one counts as
	// widening.
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
	ScopeApproval
	Resolve func(ctx context.Context) (*PluginBuild, error) `json:"-"`
}

func (r *UpgradePluginRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// PluginUpgradeOutcome is an upgrade's progression and the change it
// made.
type PluginUpgradeOutcome struct {
	PluginInstallOutcome
	FromVersion string
	ScopeChange *ScopeChange
}

// PluginUpgradePreviewRequest previews the upgrade of PluginID to
// Version on a host, as UpgradePluginRequest would run it.
type PluginUpgradePreviewRequest struct {
	HostTarget
	PluginID            string                                          `json:"plugin_id"`
	Version             string                                          `json:"version"`
	GrantedCapabilities []string                                        `json:"granted_capabilities,omitempty"`
	Resolve             func(ctx context.Context) (*PluginBuild, error) `json:"-"`
}

func (r *PluginUpgradePreviewRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Upgrade directions.
const (
	DirectionUpgrade   = "upgrade"
	DirectionDowngrade = "downgrade"
	DirectionReinstall = "reinstall"
)

// PluginUpgradePreview is what an upgrade would do on the host.
type PluginUpgradePreview struct {
	PluginID    string `json:"plugin_id"`
	FromVersion string `json:"from_version"`
	ToVersion   string `json:"to_version"`
	// Direction is upgrade, downgrade (a rollback) or reinstall.
	Direction string `json:"direction" enums:"upgrade,downgrade,reinstall"`
	// Publisher is the key that signs the target version.
	Publisher PublisherVerdict `json:"publisher"`
	// Compatible is false when the agent cannot run the target
	// version; Incompatible then says why.
	Compatible   bool                 `json:"compatible"`
	Incompatible *IncompatibleVerdict `json:"incompatible,omitempty"`
	ScopeChange  *ScopeChange         `json:"scope_change"`
	// NeedsApproval: the upgrade must send confirm_scope_change (the
	// change widens the scope and the publisher is not the system).
	NeedsApproval bool `json:"needs_approval"`
}

// PublisherVerdict is a build's publisher key, its status and whether
// the server would install it.
type PublisherVerdict struct {
	KeyID  string `json:"key_id"`
	Status string `json:"status" enums:"system,trusted,marketplace,unknown"`
	// Allowed is false when the install would be refused; Code
	// (publisher_not_trusted, publisher_key_conflict) and Reason say
	// why.
	Allowed bool   `json:"allowed"`
	Code    string `json:"code,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// IncompatibleVerdict is why an agent cannot run a build.
type IncompatibleVerdict struct {
	Code    string   `json:"code"`
	Reason  string   `json:"reason"`
	Missing []string `json:"missing,omitempty"`
}

// BulkUpgradePluginRequest upgrades one plugin to Version on every
// agent of a project that has it. ScopeApproval needs Digest: it
// approves the agents whose scope change has that digest, the others
// report needs_approval.
type BulkUpgradePluginRequest struct {
	BulkRequest
	PluginID            string   `json:"plugin_id"`
	Version             string   `json:"version"`
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
	ScopeApproval
	BulkTaskOptions
	Resolve func(ctx context.Context) (*PluginBuild, error) `json:"-"`
}

func (s *Service) registerPluginUpgrades() {
	s.PluginUpgradePreview = define(s, Spec{Name: "plugin_upgrade_preview", Action: authz.PluginsRead}, s.pluginUpgradePreview)
	s.UpgradePlugin = define(s, Spec{
		Name: "upgrade_plugin", Action: authz.PluginsManage, SideEffect: Destructive,
		Audit: pluginAudit("plugin.upgrade"),
	}, s.upgradePlugin)
	s.BulkUpgradePlugin = define(s, Spec{
		Name: "bulk_upgrade_plugin", Action: authz.PluginsManage, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "plugin.upgrade.bulk", Target: TargetProject},
	}, s.bulkUpgradePlugin)
	s.PluginUpdates = define(s, Spec{
		Name: "plugin_updates", Action: authz.PluginsRead,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "plugin.updates.list", Reads: true, Target: TargetProject},
	}, s.pluginUpdates)
}

// resolveUpgrade checks the request names a version and fetches its
// build, which must be the one asked for.
func resolveUpgrade(ctx context.Context, c *Call, pluginID, version string, resolve func(context.Context) (*PluginBuild, error)) (*PluginBuild, error) {
	if pluginID == "" || version == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "plugin_id and version are required")
	}
	c.setMeta("source", "marketplace")
	c.setMeta("plugin_id", pluginID)
	c.setMeta("version", version)
	build, err := resolveBuild(ctx, resolve)
	if err != nil {
		return nil, err
	}
	if build.PluginID != pluginID || build.Version != version {
		return nil, Errorf(apierror.CodeInvalidArgument, "resolved %s@%s, not %s@%s", build.PluginID, build.Version, pluginID, version)
	}
	return build, nil
}

func (s *Service) upgradePlugin(ctx context.Context, c *Call, req *UpgradePluginRequest) (*PluginUpgradeOutcome, error) {
	build, err := resolveUpgrade(ctx, c, req.PluginID, req.Version, req.Resolve)
	if err != nil {
		return nil, err
	}
	pub, err := s.checkPublisher(ctx, c, build)
	if err != nil {
		return nil, err
	}
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	hp, err := s.planHost(ctx, c.Host, &pushPlan{
		build: build, pub: pub, upgrade: true, requested: req.GrantedCapabilities, approval: req.ScopeApproval,
	})
	if err != nil {
		return nil, err
	}
	hp.setMeta(c)
	if err := hp.approve(); err != nil {
		return nil, err
	}
	if err := checkPluginCompat(c.Host, hp.build); err != nil {
		return nil, err
	}
	out, err := s.pushPlanned(ctx, c.Host, pluginActor(c), hp, "marketplace")
	if err != nil {
		return nil, err
	}
	c.setMeta("status", out.Status)
	return &PluginUpgradeOutcome{PluginInstallOutcome: *out, FromVersion: hp.was.GetVersion(), ScopeChange: hp.change}, nil
}

func (s *Service) pluginUpgradePreview(ctx context.Context, c *Call, req *PluginUpgradePreviewRequest) (*PluginUpgradePreview, error) {
	build, err := resolveUpgrade(ctx, c, req.PluginID, req.Version, req.Resolve)
	if err != nil {
		return nil, err
	}
	verdict, err := s.publisherVerdict(ctx, c, build)
	if err != nil {
		return nil, err
	}
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	hp, err := s.planHost(ctx, c.Host, &pushPlan{
		build: build, pub: vettedPublisher{KeyID: verdict.KeyID, Status: verdict.Status}, upgrade: true, requested: req.GrantedCapabilities,
	})
	if err != nil {
		return nil, err
	}
	out := &PluginUpgradePreview{
		PluginID: build.PluginID, FromVersion: hp.was.GetVersion(), ToVersion: build.Version,
		Direction: direction(hp.was.GetVersion(), build.Version), Publisher: verdict,
		Compatible: true, ScopeChange: hp.change,
		NeedsApproval: hp.change.Widens && verdict.Status != PublisherSystem,
	}
	var inc *PluginIncompatible
	if err := checkPluginCompat(c.Host, hp.build); errors.As(err, &inc) {
		out.Compatible = false
		out.Incompatible = &IncompatibleVerdict{Code: inc.Code, Reason: inc.Reason, Missing: inc.Missing}
	}
	return out, nil
}

// publisherVerdict classifies the key that signs b as checkPublisher
// would, reporting a refusal instead of returning it.
func (s *Service) publisherVerdict(ctx context.Context, c *Call, b *PluginBuild) (PublisherVerdict, error) {
	keyID, status, err := s.classifyPublisher(ctx, c, b)
	if err == nil {
		err = s.trustDecision(b, keyID, status)
	}
	v := PublisherVerdict{KeyID: keyID, Status: status, Allowed: err == nil}
	var refused *PluginPublisherRefused
	switch {
	case err == nil:
	case errors.As(err, &refused):
		v.KeyID, v.Code, v.Reason = refused.KeyID, refused.Code, refused.Reason
		if v.Status == "" {
			v.Status = PublisherUnknown
		}
	default:
		return v, err
	}
	return v, nil
}

// direction is how to compares with from.
func direction(from, to string) string {
	switch c := version.Compare(to, from); {
	case c > 0:
		return DirectionUpgrade
	case c < 0:
		return DirectionDowngrade
	}
	return DirectionReinstall
}

func (s *Service) bulkUpgradePlugin(ctx context.Context, c *Call, req *BulkUpgradePluginRequest) (*BulkInstallResult, error) {
	resolve := func(ctx context.Context) (*PluginBuild, error) {
		return resolveUpgrade(ctx, c, req.PluginID, req.Version, req.Resolve)
	}
	if req.PluginID == "" || req.Version == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "plugin_id and version are required")
	}
	if len(req.GrantedCapabilities) > 0 {
		c.setMeta("granted_capabilities", req.GrantedCapabilities)
	}
	return s.bulkPush(ctx, c, &bulkPush{
		kind: bulkKindPluginUpgrade, BulkRequest: req.BulkRequest, BulkTaskOptions: req.BulkTaskOptions,
		source: "marketplace", resolve: resolve, requested: req.GrantedCapabilities, approval: req.ScopeApproval,
	})
}
