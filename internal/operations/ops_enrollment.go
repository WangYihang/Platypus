package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Enrolling hosts into a project: its enrollment
// tokens (the /pat-tokens routes), install links and enrollment
// presets. All of it is hosts:enroll in the project. Tokens, links and
// presets named by id must belong to the project in the request:
// another project's is "not found".

// EnrollmentTokenRequest names an enrollment token in a project.
type EnrollmentTokenRequest struct {
	Project string
	TokenID string
	// Reason is recorded on a revocation.
	Reason string
}

func (r *EnrollmentTokenRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectEnrollmentToken, ID: r.TokenID}}
}

// IssueEnrollmentTokenRequest issues an enrollment token.
type IssueEnrollmentTokenRequest struct {
	Project          string `json:"-"`
	Description      string `json:"description,omitempty" example:"New web servers"`
	TTLSeconds       int    `json:"ttl_seconds,omitempty" example:"86400"`
	MaxUses          int    `json:"max_uses,omitempty" example:"10"`
	BindingMachineID string `json:"binding_machine_id,omitempty"`
	BindingHostAlias string `json:"binding_host_alias,omitempty"`
}

func (r *IssueEnrollmentTokenRequest) scope() Scope { return Scope{Project: r.Project} }

// ListIssuedRequest lists a project's enrollment tokens or install links.
type ListIssuedRequest struct {
	Project         string
	IncludeInactive bool
	ListPage
}

func (r *ListIssuedRequest) scope() Scope { return Scope{Project: r.Project} }

// EnrollmentTokens are enrollment tokens of a project.
type EnrollmentTokens struct {
	Tokens []*storage.EnrollmentToken
	// NextCursor is the cursor of the next page, "" on the last.
	NextCursor string
}

// EnrollmentTokenDetail is one token with its redemption attempts.
type EnrollmentTokenDetail struct {
	Token  *storage.EnrollmentToken
	Events []*storage.Activity
}

// InstallArtifactRequest names an install link in a project.
type InstallArtifactRequest struct {
	Project    string
	DownloadID string
	Reason     string
}

func (r *InstallArtifactRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectInstallArtifact, ID: r.DownloadID}}
}

// IssueInstallArtifactRequest issues an install link.
type IssueInstallArtifactRequest struct {
	Project             string               `json:"-"`
	ServerEndpoint      string               `json:"server_endpoint"`
	TargetOS            string               `json:"target_os"`
	TargetArch          string               `json:"target_arch"`
	TTLSeconds          int                  `json:"ttl_seconds"`
	MaxUses             int                  `json:"max_uses"`
	PATTTLSeconds       int                  `json:"pat_ttl_seconds"`
	PATMaxUses          int                  `json:"pat_max_uses"`
	PATBindingMachineID string               `json:"pat_binding_machine_id"`
	PATDescription      string               `json:"pat_description"`
	PluginSpecs         []storage.PluginSpec `json:"plugin_specs,omitempty"`
	AutoApprove         bool                 `json:"auto_approve"`
}

func (r *IssueInstallArtifactRequest) scope() Scope { return Scope{Project: r.Project} }

// InstallArtifacts are install links of a project.
type InstallArtifacts struct {
	Artifacts []*storage.InstallDownloadToken
	// NextCursor is the cursor of the next page, "" on the last.
	NextCursor string
}

// InstallArtifactDetail is one install link with its downloads.
type InstallArtifactDetail struct {
	Artifact *storage.InstallDownloadToken
	Events   []*storage.InstallDownloadEvent
}

// PresetRequest names an enrollment preset in a project.
type PresetRequest struct {
	Project  string
	PresetID string
}

func (r *PresetRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectPreset, ID: r.PresetID}}
}

// PresetFields are an enrollment preset's editable fields.
type PresetFields struct {
	Name                string               `json:"name"`
	Description         string               `json:"description"`
	ServerEndpoint      string               `json:"server_endpoint"`
	TargetOS            string               `json:"target_os"`
	TargetArch          string               `json:"target_arch"`
	TTLSeconds          *int                 `json:"ttl_seconds"`
	MaxUses             *int                 `json:"max_uses"`
	PATMaxUses          *int                 `json:"pat_max_uses"`
	AutoApprove         bool                 `json:"auto_approve"`
	SkipTLSVerification bool                 `json:"skip_tls_verification"`
	PluginSpecs         []storage.PluginSpec `json:"plugin_specs,omitempty"`
	PATDescription      string               `json:"pat_description"`
}

// CreatePresetRequest creates a preset.
type CreatePresetRequest struct {
	Project string
	PresetFields
}

func (r *CreatePresetRequest) scope() Scope { return Scope{Project: r.Project} }

// UpdatePresetRequest replaces a preset's fields.
type UpdatePresetRequest struct {
	Project  string
	PresetID string
	PresetFields
}

func (r *UpdatePresetRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectPreset, ID: r.PresetID}}
}

// SeedPresetsRequest adds the system presets a project lacks, for the
// platforms Platforms reports (called only once authorized).
type SeedPresetsRequest struct {
	Project   string
	Platforms func(context.Context) []storage.SeedPlatform
}

func (r *SeedPresetsRequest) scope() Scope { return Scope{Project: r.Project} }

// Presets are enrollment presets of a project.
type Presets struct {
	Presets []*storage.EnrollmentPreset
}

func enrollAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAdmin, Action: action}
}

func (s *Service) registerEnrollment() {
	enroll := func(name string, se SideEffect, audit string) Spec {
		sp := Spec{Name: name, Action: authz.HostsEnroll, Reach: ReachRefused, SideEffect: se}
		if audit != "" {
			sp.Audit = enrollAudit(audit)
		}
		return sp
	}
	s.IssueEnrollmentToken = define(s, enroll("issue_enrollment_token", Additive, "pat.issue"), s.issueEnrollmentToken)
	s.ListEnrollmentTokens = define(s, enroll("list_enrollment_tokens", ReadOnly, ""), s.listEnrollmentTokens)
	s.GetEnrollmentToken = define(s, enroll("get_enrollment_token", ReadOnly, ""), s.getEnrollmentToken)
	s.RevokeEnrollmentToken = define(s, enroll("revoke_enrollment_token", Destructive, "pat.revoke"), s.revokeEnrollmentToken)

	s.IssueInstallArtifact = define(s, enroll("issue_install_artifact", Additive, "install.issue"), s.issueInstallArtifact)
	s.ListInstallArtifacts = define(s, enroll("list_install_artifacts", ReadOnly, ""), s.listInstallArtifacts)
	s.GetInstallArtifact = define(s, enroll("get_install_artifact", ReadOnly, ""), s.getInstallArtifact)
	s.RevokeInstallArtifact = define(s, enroll("revoke_install_artifact", Destructive, "install.revoke"), s.revokeInstallArtifact)

	s.CreatePreset = define(s, enroll("create_enrollment_preset", Additive, "enrollment_preset.create"), s.createPreset)
	s.ListPresets = define(s, enroll("list_enrollment_presets", ReadOnly, ""), s.listPresets)
	s.GetPreset = define(s, enroll("get_enrollment_preset", ReadOnly, ""), s.getPreset)
	s.UpdatePreset = define(s, enroll("update_enrollment_preset", Destructive, "enrollment_preset.update"), s.updatePreset)
	s.DeletePreset = define(s, enroll("delete_enrollment_preset", Destructive, "enrollment_preset.delete"), s.deletePreset)
	s.SeedPresets = define(s, enroll("seed_enrollment_presets", Additive, "enrollment_preset.seed"), s.seedPresets)
}

// needEnrollment returns the enrollment service, or unsupported.
func (s *Service) needEnrollment() (*enrollment.Service, error) {
	if s.enrollment == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "enrollment not configured")
	}
	return s.enrollment, nil
}

// metaOf is v's JSON object as activity meta.
func metaOf(v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func (s *Service) issueEnrollmentToken(ctx context.Context, c *Call, req *IssueEnrollmentTokenRequest) (*enrollment.IssueEnrollmentTokenResult, error) {
	svc, err := s.needEnrollment()
	if err != nil {
		return nil, err
	}
	if err := nameFits("description", req.Description); err != nil {
		return nil, err
	}
	c.Meta = metaOf(req)
	c.setTarget("pat_token", "", "")
	res, err := svc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID: req.Project, IssuedByUser: c.Caller.UserID, Description: req.Description,
		TTL: time.Duration(req.TTLSeconds) * time.Second, MaxUses: req.MaxUses,
		BindingMachineID: req.BindingMachineID, BindingHostAlias: req.BindingHostAlias,
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "issue pat", Err: err}
	}
	c.setTarget("pat_token", res.TokenID, res.TokenID)
	return res, nil
}

func (s *Service) listEnrollmentTokens(ctx context.Context, _ *Call, req *ListIssuedRequest) (*EnrollmentTokens, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	toks, next, err := s.db.EnrollmentTokens().ListByProject(ctx, req.Project, req.IncludeInactive, page)
	if err != nil {
		return nil, listError("list pat tokens", err)
	}
	return &EnrollmentTokens{Tokens: toks, NextCursor: next}, nil
}

// getEnrollmentToken returns the token with its redemption attempts,
// which the activity log keeps under the historical "pat.*" names.
func (s *Service) getEnrollmentToken(ctx context.Context, c *Call, req *EnrollmentTokenRequest) (*EnrollmentTokenDetail, error) {
	tok, _ := c.Object.(*storage.EnrollmentToken)
	events, _, err := s.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{
		Actions:    []string{"pat.redeem", "pat.redeem_failed"},
		TargetType: "pat_token",
		TargetID:   req.TokenID,
		Limit:      200,
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list redemption events", Err: err}
	}
	return &EnrollmentTokenDetail{Token: tok, Events: events}, nil
}

func (s *Service) revokeEnrollmentToken(ctx context.Context, c *Call, req *EnrollmentTokenRequest) (*Done, error) {
	svc, err := s.needEnrollment()
	if err != nil {
		return nil, err
	}
	c.setTarget("pat_token", req.TokenID, req.TokenID)
	c.setMeta("reason", req.Reason)
	err = svc.RevokeEnrollmentToken(ctx, req.TokenID, c.Caller.UserID, req.Reason)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "%s not found", ObjectEnrollmentToken)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke pat", Err: err}
	}
	return &Done{}, nil
}

// knowsAddress reports whether addr leads to this server: one of its addresses,
// or a name of its own with any port.
func (s *Service) knowsAddress(ctx context.Context, addr string) bool {
	return s.ownHost == nil || s.ownHost(link.NormalizeHost(addr)) || s.settings != nil && s.settings.HasAddress(ctx, addr)
}

// knowAddress lets agents use the address of an install link. One that is new
// to the server is added to its settings, for a caller who may change them.
func (s *Service) knowAddress(ctx context.Context, c *Call, addr string) error {
	if s.knowsAddress(ctx, addr) {
		return nil
	}
	unknown := Errorf(apierror.CodeInvalidArgument, "server_endpoint: this server does not know the address %s. "+
		"An administrator who may change the settings of the server (%s) can add it: "+
		"with an install command for it, or in the settings of the server under Addresses", addr, authz.AdminSettings)
	if s.settings == nil {
		return unknown
	}
	_, err := s.SetSetting.Do(ctx, c.Caller, &SetSettingRequest{
		Key: settings.KeyServerAddresses, Value: s.settings.RememberedAddresses(ctx, addr),
	})
	if Refused(err) {
		return unknown
	}
	return err
}

func checkServerEndpoint(endpoint string) error {
	if err := link.CheckEndpoint(endpoint); err != nil {
		return Errorf(apierror.CodeInvalidArgument, "server_endpoint: %s", err)
	}
	return nil
}

func (s *Service) issueInstallArtifact(ctx context.Context, c *Call, req *IssueInstallArtifactRequest) (*enrollment.InstallArtifact, error) {
	req.ServerEndpoint = strings.TrimSpace(req.ServerEndpoint)
	if err := checkServerEndpoint(req.ServerEndpoint); err != nil {
		return nil, err
	}
	if err := nameFits("pat_description", req.PATDescription); err != nil {
		return nil, err
	}
	if err := refuseSecretsInSpecs(req.PluginSpecs); err != nil {
		return nil, err
	}
	if err := s.knowAddress(ctx, c, req.ServerEndpoint); err != nil {
		return nil, err
	}
	svc, err := s.needEnrollment()
	if err != nil {
		return nil, err
	}
	c.Meta = metaOf(req)
	c.setTarget("install_download", "", "")
	res, err := svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID: req.Project, IssuedByUser: c.Caller.UserID, ServerEndpoint: req.ServerEndpoint,
		TargetOS: req.TargetOS, TargetArch: req.TargetArch,
		TTL: time.Duration(req.TTLSeconds) * time.Second, MaxUses: req.MaxUses,
		PATTTL: time.Duration(req.PATTTLSeconds) * time.Second, PATMaxUses: req.PATMaxUses,
		PATBindingMachineID: req.PATBindingMachineID, PATDescription: req.PATDescription,
		AutoApprove: req.AutoApprove, PluginSpecs: req.PluginSpecs,
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "issue install artifact", Err: err}
	}
	c.setTarget("install_download", res.DownloadID, res.DownloadID)
	if res.Through, err = s.enrollThrough(ctx, req.Project, res.DownloadID); err != nil {
		log.L.Warn("relay: the install command does not lead through other hosts", "error", err.Error())
	}
	return res, nil
}

func (s *Service) listInstallArtifacts(ctx context.Context, _ *Call, req *ListIssuedRequest) (*InstallArtifacts, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	toks, next, err := s.db.InstallDownloadTokens().ListByProject(ctx, req.Project, req.IncludeInactive, page)
	if err != nil {
		return nil, listError("list install tokens", err)
	}
	return &InstallArtifacts{Artifacts: toks, NextCursor: next}, nil
}

func (s *Service) getInstallArtifact(ctx context.Context, c *Call, req *InstallArtifactRequest) (*InstallArtifactDetail, error) {
	tok, _ := c.Object.(*storage.InstallDownloadToken)
	events, err := s.db.InstallDownloadEvents().ListByDownload(ctx, req.DownloadID, 200)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list events", Err: err}
	}
	return &InstallArtifactDetail{Artifact: tok, Events: events}, nil
}

func (s *Service) revokeInstallArtifact(ctx context.Context, c *Call, req *InstallArtifactRequest) (*Done, error) {
	svc, err := s.needEnrollment()
	if err != nil {
		return nil, err
	}
	c.setTarget("install_download", req.DownloadID, req.DownloadID)
	c.setMeta("reason", req.Reason)
	err = svc.RevokeInstallDownload(ctx, req.DownloadID, c.Caller.UserID, req.Reason)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "%s not found", ObjectInstallArtifact)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke install artifact", Err: err}
	}
	s.db.Relay().Notify()
	return &Done{}, nil
}

// errDuplicatePreset is the answer to a preset name already taken in
// the project.
func errDuplicatePreset(c *Call) error {
	c.setOutcome(storage.OutcomeDenied, "duplicate name")
	return Errorf(apierror.CodeAlreadyExists, "a preset with that name already exists in this project")
}

// validPreset trims the name and requires one. The server address may be empty.
// was is the preset before a change, else empty: its longer texts may stay.
func validPreset(f *PresetFields, was *storage.EnrollmentPreset) error {
	if err := refuseSecretsInSpecs(f.PluginSpecs); err != nil {
		return err
	}
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return Errorf(apierror.CodeInvalidArgument, "name is required")
	}
	if f.Name != was.Name {
		if err := nameFits("name", f.Name); err != nil {
			return err
		}
	}
	if f.PATDescription != was.PATDescription {
		if err := nameFits("pat_description", f.PATDescription); err != nil {
			return err
		}
	}
	f.ServerEndpoint = strings.TrimSpace(f.ServerEndpoint)
	if f.ServerEndpoint != "" {
		return checkServerEndpoint(f.ServerEndpoint)
	}
	return nil
}

// applyPreset copies f onto p.
func applyPreset(p *storage.EnrollmentPreset, f *PresetFields) {
	p.Name, p.Description, p.ServerEndpoint = f.Name, f.Description, f.ServerEndpoint
	p.TargetOS, p.TargetArch = f.TargetOS, f.TargetArch
	p.TTLSeconds, p.MaxUses, p.PATMaxUses = f.TTLSeconds, f.MaxUses, f.PATMaxUses
	p.AutoApprove, p.SkipTLSVerification = f.AutoApprove, f.SkipTLSVerification
	p.PluginSpecs, p.PATDescription = f.PluginSpecs, f.PATDescription
}

func (s *Service) createPreset(ctx context.Context, c *Call, req *CreatePresetRequest) (*storage.EnrollmentPreset, error) {
	if err := validPreset(&req.PresetFields, &storage.EnrollmentPreset{}); err != nil {
		return nil, err
	}
	c.Meta = metaOf(req.PresetFields)
	id, err := storage.NewPresetID()
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "id gen", Err: err}
	}
	c.setTarget("enrollment_preset", id, id)
	now := time.Now().UTC()
	p := &storage.EnrollmentPreset{
		PresetID: id, ProjectID: req.Project, CreatedByUser: c.Caller.UserID, CreatedAt: now, UpdatedAt: now,
	}
	applyPreset(p, &req.PresetFields)
	if err := s.db.EnrollmentPresets().Create(ctx, p); err != nil {
		if storage.IsUniqueViolation(err) {
			return nil, errDuplicatePreset(c)
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create preset", Err: err}
	}
	return p, nil
}

func (s *Service) listPresets(ctx context.Context, _ *Call, req *ProjectRequest) (*Presets, error) {
	rows, err := s.db.EnrollmentPresets().ListByProject(ctx, req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list presets", Err: err}
	}
	return &Presets{Presets: rows}, nil
}

func (s *Service) getPreset(_ context.Context, c *Call, _ *PresetRequest) (*storage.EnrollmentPreset, error) {
	p, _ := c.Object.(*storage.EnrollmentPreset)
	return p, nil
}

func (s *Service) updatePreset(ctx context.Context, c *Call, req *UpdatePresetRequest) (*storage.EnrollmentPreset, error) {
	p, _ := c.Object.(*storage.EnrollmentPreset)
	if err := validPreset(&req.PresetFields, p); err != nil {
		return nil, err
	}
	c.Meta = metaOf(req.PresetFields)
	c.setTarget("enrollment_preset", req.PresetID, req.PresetID)
	applyPreset(p, &req.PresetFields)
	p.UpdatedAt = time.Now().UTC()
	if err := s.db.EnrollmentPresets().Update(ctx, p); err != nil {
		switch {
		case storage.IsUniqueViolation(err):
			return nil, errDuplicatePreset(c)
		case errors.Is(err, storage.ErrNotFound):
			return nil, Errorf(apierror.CodeNotFound, "%s not found", ObjectPreset)
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "update preset", Err: err}
	}
	return p, nil
}

func (s *Service) deletePreset(ctx context.Context, c *Call, req *PresetRequest) (*Done, error) {
	c.setTarget("enrollment_preset", req.PresetID, req.PresetID)
	if err := s.db.EnrollmentPresets().Delete(ctx, req.PresetID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete preset", Err: err}
	}
	return &Done{}, nil
}

// seedPresets adds the system presets the project lacks, for the
// platforms the live install manifest provides. Idempotent.
func (s *Service) seedPresets(ctx context.Context, c *Call, req *SeedPresetsRequest) (*Presets, error) {
	c.setTarget("enrollment_preset", "", "")
	var platforms []storage.SeedPlatform
	if req.Platforms != nil {
		platforms = req.Platforms(ctx)
	}
	rows, err := s.db.EnrollmentPresets().SeedSystemPresets(ctx, req.Project, platforms, time.Now().UTC(), c.Caller.UserID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "seed presets", Err: err}
	}
	return &Presets{Presets: rows}, nil
}
