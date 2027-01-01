package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Server-wide admin settings: the server permission
// admin:settings. Changes are audited here; the registry stamps who
// made them on the setting.

// SettingsRequest lists every setting.
type SettingsRequest struct{}

func (*SettingsRequest) scope() Scope { return Scope{Server: true} }

// Settings describe every registered setting.
type Settings struct {
	Settings []settings.SettingDescriptor
}

// SetSettingRequest overrides a setting; Value is JSON of its type.
// Reset requests carry the key only.
type SetSettingRequest struct {
	Key   string
	Value string
}

func (r *SetSettingRequest) scope() Scope {
	return Scope{Server: true, Session: r.Key == settings.KeyAuthRequireSecondFactor}
}

func (s *Service) registerSettings() {
	s.GetServerBackup = define(s, Spec{Name: "get_server_backup", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.getServerBackup)
	s.GetServerStorage = define(s, Spec{Name: "get_server_storage", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.getServerStorage)
	s.GetServerChecks = define(s, Spec{Name: "get_server_checks", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.getServerChecks)
	s.GetNewVersion = define(s, Spec{Name: "get_new_version", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.getNewVersion)
	s.HideNewVersion = define(s, Spec{
		Name: "hide_new_version", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: settingsAudit("new_version.hide"),
	}, s.hideNewVersion)
	s.GetUsageStatistics = define(s, Spec{Name: "get_usage_statistics", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.getUsageStatistics)
	s.SetUsageStatistics = define(s, Spec{
		Name: "set_usage_statistics", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: settingsAudit("usage_statistics.set"),
	}, s.setUsageStatistics)
	s.ListSettings = define(s, Spec{Name: "list_settings", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.listSettings)
	s.SecondFactorCoverage = define(s, Spec{Name: "second_factor_coverage", Action: authz.AdminSettings, Reach: ReachNoHosts}, s.secondFactorCoverage)
	s.SetSetting = define(s, Spec{
		Name: "set_setting", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: settingsAudit("settings.set"),
	}, s.setSetting)
	s.ResetSetting = define(s, Spec{
		Name: "reset_setting", Action: authz.AdminSettings, Reach: ReachNoHosts, SideEffect: Destructive, Audit: settingsAudit("settings.reset"),
	}, s.resetSetting)
}

func settingsAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAdmin, Action: action}
}

// needSettings returns the settings registry, or unavailable.
func (s *Service) needSettings() (*settings.Registry, error) {
	if s.settings == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "settings not configured")
	}
	return s.settings, nil
}

func (s *Service) listSettings(ctx context.Context, _ *Call, _ *SettingsRequest) (*Settings, error) {
	reg, err := s.needSettings()
	if err != nil {
		return nil, err
	}
	descs, err := reg.DescribeAll(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "describe settings", Err: err}
	}
	return &Settings{Settings: descs}, nil
}

// settingError maps a registry failure.
func settingError(err error, msg string) error {
	switch {
	case errors.Is(err, settings.ErrUnknownKey):
		return Errorf(apierror.CodeNotFound, "unknown setting key")
	case errors.Is(err, settings.ErrBadValue):
		return Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}

func (s *Service) setSetting(ctx context.Context, c *Call, req *SetSettingRequest) (*Done, error) {
	reg, err := s.needSettings()
	if err != nil {
		return nil, err
	}
	c.setTarget("setting", req.Key, req.Key)
	c.setMeta("value", req.Value)
	if err := s.mayRequireSecondFactor(ctx, c, req); err != nil {
		return nil, err
	}
	if err := s.changeSetting(ctx, c, reg, req.Key, func() error { return reg.Set(ctx, req.Key, req.Value, c.Caller.UserID) }); err != nil {
		return nil, settingError(err, "set")
	}
	return &Done{}, nil
}

func (s *Service) resetSetting(ctx context.Context, c *Call, req *SetSettingRequest) (*Done, error) {
	reg, err := s.needSettings()
	if err != nil {
		return nil, err
	}
	c.setTarget("setting", req.Key, req.Key)
	if err := s.changeSetting(ctx, c, reg, req.Key, func() error { return reg.Reset(ctx, req.Key, c.Caller.UserID) }); err != nil {
		return nil, settingError(err, "reset")
	}
	return &Done{}, nil
}
