package operations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Settings of a plugin on a host, which may name secrets of the project
// (docs/design/plugin-secrets.md). The values are put in on the way to the
// agent and are nowhere else: not in the database, an answer, a log or an error.

// Why a plugin does not get its saved settings.
const (
	// settingsSecretGone: a secret that they name was revoked, and no other has
	// its name.
	settingsSecretGone = "secret_gone"
	// settingsPluginChanged: they do not fit the plugin any more, or it has
	// another publisher or may do more than when somebody chose the secrets.
	settingsPluginChanged = "plugin_changed"
)

// PluginSettingsRequest names a plugin on a host.
type PluginSettingsRequest struct {
	HostTarget
	PluginID string `json:"plugin_id"`
}

func (r *PluginSettingsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// PluginSettings are the settings of a plugin on a host and what they can be.
type PluginSettings struct {
	PluginID string `json:"plugin_id"`
	// Version, PublisherKeyID, GrantedCapabilities and DeclaredScopes are what
	// the plugin is and may do with a secret. Digest is of these: saving names
	// it, so that nobody chooses a secret for a plugin other than they saw.
	Version             string                         `json:"version"`
	PublisherKeyID      string                         `json:"publisher_key_id"`
	GrantedCapabilities []string                       `json:"granted_capabilities"`
	DeclaredScopes      []pluginbundle.CapabilityScope `json:"declared_scopes"`
	Digest              string                         `json:"digest"`
	// Schema is a JSON Schema from the host; absent if the plugin takes no
	// settings, or its agent is too old to say so.
	Schema        json.RawMessage `json:"schema,omitempty" swaggertype:"object"`
	SchemaVersion int             `json:"schema_version"`
	// SecretFields are JSON pointers of the settings that take a secret.
	SecretFields []string `json:"secret_fields"`
	// Settings have {"$secret": "sec_..."} for a secret, never its value.
	Settings json.RawMessage `json:"settings" swaggertype:"object"`
	SavedAt  *time.Time      `json:"saved_at,omitempty"`
	// Need is why the plugin does not get these settings.
	Need string `json:"need,omitempty" enums:"secret_gone,plugin_changed"`
	// NotSent is why the host does not have them yet, after saving.
	NotSent string `json:"not_sent,omitempty"`
}

// SavePluginSettingsRequest replaces the settings of a plugin on a host. No
// settings take away what it has.
type SavePluginSettingsRequest struct {
	HostTarget
	PluginID string `json:"plugin_id"`
	// Digest is that of PluginSettings, for the plugin that they saw.
	Digest   string         `json:"digest"`
	Settings map[string]any `json:"settings"`
	// BadInput is as in EnablePluginRequest.
	BadInput string `json:"-"`
}

func (r *SavePluginSettingsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

func (s *Service) registerPluginSettings() {
	s.GetPluginSettings = define(s, Spec{Name: "get_plugin_settings", Action: authz.PluginsRead, Reach: ReachHost}, s.getPluginSettings)
	s.SavePluginSettings = define(s, Spec{
		Name: "save_plugin_settings", Action: authz.PluginsManage, Reach: ReachHost, SideEffect: Destructive,
		Audit: pluginAudit("plugin.settings"),
	}, s.savePluginSettings)
}

// livePlugin is one plugin of the call's host.
func (s *Service) livePlugin(ctx context.Context, c *Call, id string) (*v2pb.PluginInfo, error) {
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	return s.listedPlugin(ctx, c.Host, id)
}

// listedPlugin is one plugin of h, as its agent lists it now.
func (s *Service) listedPlugin(ctx context.Context, h *storage.Host, id string) (*v2pb.PluginInfo, error) {
	plugins, err := s.livePlugins(ctx, h)
	if err != nil {
		return nil, err
	}
	info := findPlugin(plugins, id)
	if info == nil {
		return nil, Errorf(apierror.CodeNotFound, "plugin %s is not installed on this host", id)
	}
	return info, nil
}

func (s *Service) getPluginSettings(ctx context.Context, c *Call, req *PluginSettingsRequest) (*PluginSettings, error) {
	info, err := s.livePlugin(ctx, c, req.PluginID)
	if err != nil {
		return nil, err
	}
	saved, err := s.db.HostPluginSettings().Get(ctx, c.Host.ID, req.PluginID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the plugin's settings", Err: err}
	}
	may := mayDo(info)
	out := &PluginSettings{
		PluginID: info.GetId(), Version: info.GetVersion(), PublisherKeyID: may.PublisherKeyID,
		GrantedCapabilities: may.Granted, DeclaredScopes: may.Scopes, Digest: shownDigest(info), Schema: info.GetConfigSchemaJson(),
		SchemaVersion: int(info.GetConfigSchemaVersion()), SecretFields: info.GetConfigSecretFields(), Settings: json.RawMessage("{}"),
	}
	if len(out.Schema) > pluginbundle.MaxConfigSchemaBytes || !json.Valid(out.Schema) {
		out.Schema = nil // as good as none; it is from the host
	}
	if out.SecretFields == nil {
		out.SecretFields = []string{}
	}
	if saved != nil {
		out.Settings, out.SavedAt = saved.Settings, &saved.UpdatedAt
		got, err := s.resolveSettings(ctx, c.Host.ProjectID, saved, info)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the plugin's settings", Err: err}
		}
		out.Need = got.need
	}
	return out, nil
}

func (s *Service) savePluginSettings(ctx context.Context, c *Call, req *SavePluginSettingsRequest) (*PluginSettings, error) {
	if req.BadInput != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", req.BadInput)
	}
	c.setMeta("plugin_id", req.PluginID)
	if req.Settings == nil {
		req.Settings = map[string]any{}
	}
	// Before anything else is said about them. Also if they stay the same: with
	// another address, a plugin would send the old password there.
	if namesSecret(req.Settings) {
		project := authz.Resource{ProjectID: c.Host.ProjectID}
		if _, err := s.authz.Authorize(ctx, &c.Caller.Principal, authz.ProjectsSecrets, project); err != nil {
			return nil, refuse(fromAuthz(err))
		}
		c.alsoNeeds = append(c.alsoNeeds, need{authz.ProjectsSecrets, project})
	}
	info, err := s.livePlugin(ctx, c, req.PluginID)
	if err != nil {
		return nil, err
	}
	row, err := s.checkSettings(ctx, c, info, req)
	if err != nil {
		return nil, err
	}
	if err := s.db.HostPluginSettings().Save(ctx, row); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "save the plugin's settings", Err: err}
	}
	notSent := s.givePluginSettings(ctx, c.Host)[req.PluginID]
	out, err := s.getPluginSettings(ctx, c, &PluginSettingsRequest{HostTarget: req.HostTarget, PluginID: req.PluginID})
	if err != nil {
		return nil, err
	}
	if notSent != nil {
		out.NotSent = notSent.Error()
	}
	return out, nil
}

// checkSettings is the row to save for req.
func (s *Service) checkSettings(ctx context.Context, c *Call, info *v2pb.PluginInfo, req *SavePluginSettingsRequest) (*storage.HostPluginSettings, error) {
	if req.Digest != shownDigest(info) {
		return nil, Errorf(apierror.CodeChangedMeanwhile, "the plugin has changed, look again: its version, its publisher or what it may do is another now")
	}
	raw, err := json.Marshal(req.Settings)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "settings: %v", err)
	}
	row := &storage.HostPluginSettings{
		HostID: c.Host.ID, PluginID: info.GetId(), Settings: raw, SchemaVersion: int(info.GetConfigSchemaVersion()),
		MayDo: mayDo(info), UpdatedBy: c.Caller.UserID, UpdatedAt: time.Now().UTC(),
	}
	if len(req.Settings) == 0 {
		return row, nil
	}
	if len(info.GetConfigSchemaJson()) == 0 {
		return nil, Errorf(apierror.CodeUnsupported, "the plugin takes no settings, or the host's agent is too old for them")
	}
	if field := plainSecret(req.Settings, info.GetConfigSecretFields()); field != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, `%s takes a secret of the project, {"$secret": "sec_..."}, and no value`, field)
	}
	values, ids, err := s.withSecrets(ctx, c.Host.ProjectID, req.Settings, info.GetConfigSecretFields())
	c.setMeta("secrets", ids)
	if errors.Is(err, errSecretGone) || errors.Is(err, errStrayReference) {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read a secret", Err: err}
	}
	if err := plugin.CheckSettings(info.GetConfigSchemaJson(), values, info.GetConfigSecretFields()); err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err)
	}
	return row, nil
}

func mayDo(info *v2pb.PluginInfo) storage.PluginMayDo {
	return storage.PluginMayDo{
		PublisherKeyID: strings.ToLower(info.GetPublisherKeyId()), Granted: sortedSet(info.GetCapabilities()),
		Scopes: pluginbundle.ScopesFromProto(info.GetDeclaredScopes()),
	}
}

// shownDigest is of what somebody who chooses a secret for the plugin sees.
func shownDigest(info *v2pb.PluginInfo) string {
	b, _ := json.Marshal(struct {
		ID, Version string
		MayDo       storage.PluginMayDo
	}{info.GetId(), info.GetVersion(), mayDo(info)})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// maysMore reports whether a plugin has another publisher or can do more than
// it could then.
func maysMore(then, now storage.PluginMayDo) bool {
	if then.PublisherKeyID != now.PublisherKeyID {
		return true
	}
	for _, family := range now.Granted {
		if family != alwaysGranted && !slices.Contains(then.Granted, family) {
			return true
		}
	}
	return pluginbundle.DiffScopes(scopesOf(then.Scopes, now.Granted), scopesOf(now.Scopes, now.Granted), nil).Widens()
}

const secretKey = "$secret"

// secretID is the id in a reference to a secret, "" if v is none.
func secretID(v any) string {
	m, _ := v.(map[string]any)
	id, _ := m[secretKey].(string)
	if len(m) != 1 {
		return ""
	}
	return id
}

// namesSecret reports whether there is something like a reference in v.
func namesSecret(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if k == secretKey || namesSecret(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(t, namesSecret)
	}
	return false
}

var (
	errSecretGone     = errors.New("there is no such secret in the project, or it was revoked")
	errStrayReference = errors.New("a secret is named in a setting that takes none")
)

// withSecrets is a copy of settings with the values of the secrets in it, and
// the ids of these.
func (s *Service) withSecrets(ctx context.Context, projectID string, settings map[string]any, fields []string) (values map[string]any, ids []string, err error) {
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, nil, err
	}
	found := map[string]string{}
	for _, field := range fields {
		v, _ := pluginbundle.SettingAt(values, field)
		if id := secretID(v); id != "" {
			found[field] = id
			pluginbundle.SetSetting(values, field, "")
		}
	}
	// A value of a secret may look like a reference; what is left here is none.
	if namesSecret(values) {
		return nil, nil, errStrayReference
	}
	for field, id := range found {
		value, current, err := s.secretValue(ctx, projectID, id)
		if err != nil {
			return nil, nil, err
		}
		pluginbundle.SetSetting(values, field, value)
		ids = append(ids, current)
	}
	return values, ids, nil
}

// secretValue is the value of what a choice of id means now, and its own id.
func (s *Service) secretValue(ctx context.Context, projectID, id string) (value, current string, err error) {
	secret, err := s.db.ProjectSecrets().Current(ctx, id)
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrSecretRevoked) {
		return "", "", errSecretGone
	}
	if err != nil {
		return "", "", err
	}
	if secret.ProjectID != projectID {
		return "", "", errSecretGone
	}
	plain, err := secret.Value()
	defer clear(plain)
	return string(plain), secret.SecretID, err
}

// resolved is what a plugin is to get for its saved settings.
type resolved struct {
	config []byte
	need   string   // why it gets none
	used   []string // the secrets in config
}

// resolveSettings works out what the plugin is to get for saved. An error is
// one of the database.
func (s *Service) resolveSettings(ctx context.Context, projectID string, saved *storage.HostPluginSettings, info *v2pb.PluginInfo) (resolved, error) {
	var settings map[string]any
	if err := json.Unmarshal(saved.Settings, &settings); err != nil {
		return resolved{}, errors.New("the saved settings are no JSON object")
	}
	if len(settings) == 0 {
		return resolved{}, nil
	}
	changed, fields := resolved{need: settingsPluginChanged}, info.GetConfigSecretFields()
	// A setting that has become a secret one since is there in clear.
	if saved.SchemaVersion != int(info.GetConfigSchemaVersion()) || plainSecret(settings, fields) != "" ||
		namesSecret(settings) && maysMore(saved.MayDo, mayDo(info)) {
		return changed, nil
	}
	values, used, err := s.withSecrets(ctx, projectID, settings, fields)
	switch {
	case errors.Is(err, errSecretGone):
		return resolved{need: settingsSecretGone}, nil
	case errors.Is(err, errStrayReference):
		return changed, nil
	case err != nil:
		return resolved{}, err
	}
	if plugin.CheckSettings(info.GetConfigSchemaJson(), values, fields) != nil {
		return changed, nil
	}
	config, err := json.Marshal(values)
	return resolved{config: config, used: used}, err
}

// plainSecret is the first of fields that has something else than a reference
// to a secret in settings, "" if none has.
func plainSecret(settings map[string]any, fields []string) string {
	for _, field := range fields {
		if v, ok := pluginbundle.SettingAt(settings, field); ok && secretID(v) == "" {
			return field
		}
	}
	return ""
}

// noteSettingsNeeds fills in SettingsNeed of the plugins of h.
func (s *Service) noteSettingsNeeds(ctx context.Context, h *storage.Host, live []*v2pb.PluginInfo, out []InstalledPlugin) error {
	rows, err := s.db.HostPluginSettings().OfHost(ctx, h.ID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read the settings of the plugins", Err: err}
	}
	for _, row := range rows {
		i := slices.IndexFunc(out, func(p InstalledPlugin) bool { return p.ID == row.PluginID })
		if i < 0 {
			continue
		}
		got, err := s.resolveSettings(ctx, h.ProjectID, row, findPlugin(live, row.PluginID))
		if err != nil {
			return &Error{Kind: apierror.CodeInternal, Msg: "read the settings of the plugins", Err: err}
		}
		out[i].SettingsNeed = got.need
	}
	return nil
}

// settingsTries is how often settings are sent again because they changed
// while they were sent.
const settingsTries = 5

// givePluginSettings sends h the settings of its plugins, and to one that is
// not to have them (need) that it has none. It returns what failed, by plugin;
// the next connection of the host tries again.
func (s *Service) givePluginSettings(ctx context.Context, h *storage.Host) map[string]error {
	if s.db == nil || s.links == nil || h == nil {
		return nil
	}
	// What is to be sent does not depend on who caused it.
	ctx = storage.WithWriteCheck(ctx, nil)
	rows, err := s.db.HostPluginSettings().OfHost(ctx, h.ID)
	if err != nil {
		log.L.Warn("plugin settings: read", "host_id", h.ID, "error", err.Error())
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	failed := map[string]error{}
	live, err := s.livePlugins(ctx, h)
	for _, row := range rows {
		rowErr := err
		if info := findPlugin(live, row.PluginID); info != nil && len(info.GetConfigSchemaJson()) > 0 {
			rowErr = s.sendSettings(ctx, h, info)
		}
		if rowErr != nil {
			failed[row.PluginID] = rowErr
			log.L.Warn("plugin settings: not sent", "agent_id", h.AgentID, "plugin_id", row.PluginID, "error", rowErr.Error())
		}
	}
	return failed
}

// sendSettings sends the settings of one plugin, and again if they changed
// meanwhile: so the last ones win, whoever sends them, also with several
// servers. It starts anew if the plugin itself was replaced since info.
func (s *Service) sendSettings(ctx context.Context, h *storage.Host, info *v2pb.PluginInfo) error {
	var sent []byte
	delivered := false
	for range settingsTries {
		now, err := s.settingsNow(ctx, h, info)
		if err != nil {
			return err
		}
		if delivered && bytes.Equal(now.config, sent) {
			return s.db.ProjectSecrets().Used(ctx, now.used)
		}
		if delivered, err = s.configure(ctx, h, info, now.config); err != nil {
			return err
		}
		sent = now.config
		if delivered {
			continue
		}
		// What the copy that is there now may do decides anew.
		if info, err = s.listedPlugin(ctx, h, info.GetId()); err != nil {
			return err
		}
	}
	return fmt.Errorf("they or the plugin changed %d times while they were sent", settingsTries)
}

// settingsNow is what the plugin is to have by the database.
func (s *Service) settingsNow(ctx context.Context, h *storage.Host, info *v2pb.PluginInfo) (resolved, error) {
	row, err := s.db.HostPluginSettings().Get(ctx, h.ID, info.GetId())
	if err != nil || row == nil {
		return resolved{}, err
	}
	return s.resolveSettings(ctx, h.ProjectID, row, info)
}

// configure gives config to the copy of the plugin that info describes. It is
// not delivered if the agent has another by now.
func (s *Service) configure(ctx context.Context, h *storage.Host, info *v2pb.PluginInfo, config []byte) (delivered bool, err error) {
	resp, err := s.pluginMgmtTo(ctx, h.AgentID, &v2pb.PluginMgmtRequest{Op: &v2pb.PluginMgmtRequest_Configure{Configure: &v2pb.PluginConfigureRequest{
		PluginId: info.GetId(), ConfigJson: config, Digest: info.GetDigest(),
	}}}, "plugins-configure")
	if err != nil {
		return false, err
	}
	if resp.GetConfigure().GetChanged() {
		return false, nil
	}
	if msg := resp.GetConfigure().GetError(); msg != "" {
		return false, AgentError(msg)
	}
	return true, nil
}

// giveAgentSettings is givePluginSettings for the host of an agent that has
// connected.
func (s *Service) giveAgentSettings(ctx context.Context, agentID string) {
	h, err := s.db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Warn("plugin settings: lookup host", "agent_id", agentID, "error", err.Error())
		}
		return
	}
	s.givePluginSettings(ctx, h)
}

// maxSettingsHosts is how many hosts get a changed secret at once.
const maxSettingsHosts = 8

// secretChanged sends the hosts whose plugins have the secret of this name what
// they are to have now. It goes on after the call. A host that is offline, or
// that a stopping server does not reach, gets it when it connects.
func (s *Service) secretChanged(ctx context.Context, projectID, name string) {
	if s.links == nil {
		return
	}
	dr := drain.FromContext(ctx)
	over := dr.TrackLink()
	work, end := dr.UntilBegin(context.WithoutCancel(ctx))
	go func() {
		defer over()
		defer end()
		_ = log.Guard("sending a changed secret", func() error {
			hosts, err := s.hostsWithSecret(work, projectID, name)
			if err != nil {
				log.L.Warn("plugin settings: hosts of a changed secret", "project_id", projectID, "error", err.Error())
			}
			var wg sync.WaitGroup
			places := make(chan struct{}, maxSettingsHosts)
			for _, h := range hosts {
				if work.Err() != nil {
					break
				}
				places <- struct{}{}
				wg.Go(func() {
					defer func() { <-places }()
					_ = log.Guard("sending a changed secret to a host", func() error {
						s.givePluginSettings(work, h)
						return nil
					})
				})
			}
			wg.Wait()
			return nil
		})
	}()
}

// hostsWithSecret are the connected hosts with a plugin whose settings name a
// secret of this name, active or revoked.
func (s *Service) hostsWithSecret(ctx context.Context, projectID, name string) ([]*storage.Host, error) {
	secrets, err := s.db.ProjectSecrets().ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.HostPluginSettings().WithSecrets(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var hosts []*storage.Host
	for _, row := range rows {
		if len(hosts) > 0 && hosts[len(hosts)-1].ID == row.HostID {
			continue
		}
		if !slices.ContainsFunc(secrets, func(x storage.ProjectSecretRedacted) bool {
			return x.Name == name && bytes.Contains(row.Settings, []byte(x.SecretID))
		}) {
			continue
		}
		h, err := s.db.Hosts().GetByID(ctx, row.HostID)
		if errors.Is(err, storage.ErrNotFound) {
			continue // removed just now
		}
		if err != nil {
			return hosts, err
		}
		if _, ok := s.links.Get(h.AgentID); ok {
			hosts = append(hosts, h)
		}
	}
	return hosts, nil
}

// refuseSecretsInSpecs keeps references to secrets out of what is installed on
// new hosts: whoever has the install link would get the secret.
func refuseSecretsInSpecs(specs []storage.PluginSpec) error {
	for _, spec := range specs {
		var config any
		if len(spec.ConfigOverrides) > 0 && json.Unmarshal(spec.ConfigOverrides, &config) == nil && namesSecret(config) {
			return Errorf(apierror.CodeInvalidArgument, "plugin_specs: the settings of %s name a secret; choose it on the page of the host once it is there", spec.PluginID)
		}
	}
	return nil
}
