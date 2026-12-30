package operations

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The host control proof: a token the server issues per host and the
// sys-home-proof plugin writes to ~/.platypus/proof.json, so whoever
// controls the host can show it is the one the server manages. Read
// it (hosts:read) or rotate it (hosts:exec, the operator tier); the
// agent link writes it after every connect (HostHooks).

// System plugins the server calls on its own.
const (
	SysHomeProofPluginID  = "com.platypus.sys-home-proof"
	sysHomeProofMethod    = "write_proof"
	SysCronRebootPluginID = "com.platypus.sys-cron-reboot-linux"
	sysCronRebootMethod   = "install_reboot"

	hostControlProofTimeout = 30 * time.Second
	cronRebootTimeout       = 15 * time.Second
	homeProofTokenBytes     = 32
	// pluginCallTimeoutMS bounds one system plugin call on the agent.
	pluginCallTimeoutMS = 30_000
)

// ControlProofResult is a host and its proof state; Proof is nil when
// none was issued yet.
type ControlProofResult struct {
	Host  *storage.Host
	Proof *storage.HostControlProof
}

func (s *Service) registerControlProof() {
	s.GetControlProof = define(s, Spec{Name: "get_control_proof", Action: authz.HostsRead, Reach: ReachHost}, s.getControlProof)
	s.RotateControlProof = define(s, Spec{
		Name: "rotate_control_proof", Action: authz.HostsExec, Reach: ReachHost, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategoryAdmin, Action: "host.control_proof.rotate", Target: TargetHost},
	}, s.rotateControlProof)
}

func (s *Service) getControlProof(ctx context.Context, c *Call, _ *GetHostRequest) (*ControlProofResult, error) {
	proof, err := s.db.HostControlProofs().Get(ctx, c.Host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return &ControlProofResult{Host: c.Host}, nil
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load control proof", Err: err}
	}
	return &ControlProofResult{Host: c.Host, Proof: proof}, nil
}

// rotateControlProof always stores a new token; with the agent
// connected it also writes it at once and returns the outcome
// (last_error set when that write failed).
func (s *Service) rotateControlProof(ctx context.Context, c *Call, _ *GetHostRequest) (*ControlProofResult, error) {
	ctx, cancel := context.WithTimeout(ctx, hostControlProofTimeout)
	defer cancel()
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	host := c.Host
	proof, err := rotateHostControlProof(ctx, s.db, host)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "rotate control proof token", Err: err}
	}
	if s.links != nil && host.AgentID != "" {
		if _, connected := s.links.Get(host.AgentID); connected {
			updated, writeErr := writeHostControlProof(ctx, s.links, s.db, host)
			if writeErr != nil {
				log.L.Warn("host control proof: rotate write failed",
					"host_id", host.ID, "agent_id", host.AgentID, "error", writeErr.Error())
			}
			if updated != nil {
				proof = updated
			}
		}
	}
	return &ControlProofResult{Host: host, Proof: proof}, nil
}

func proofTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// pluginWriteProofRequest is what sys-home-proof's write_proof takes.
// The plugin computes the home path itself and writes schema 1 JSON
// with these values.
type pluginWriteProofRequest struct {
	Token     string `json:"token"`
	IssuedAt  string `json:"issued_at"`
	WrittenAt string `json:"written_at"`
	HostID    string `json:"host_id"`
}

// pluginWriteProofResponse is what sys-home-proof returns.
type pluginWriteProofResponse struct {
	Path         string `json:"path"`
	BytesWritten int    `json:"bytes_written"`
	Status       string `json:"status"`
	Error        string `json:"error"`
}

func newHomeProofToken() (string, error) {
	buf := make([]byte, homeProofTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate proof token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// ensureHostControlProof returns the host's persisted proof state,
// generating and storing a token on first use. The token stays stable
// across reconnects until an operator rotates it.
func ensureHostControlProof(ctx context.Context, db *storage.DB, host *storage.Host) (*storage.HostControlProof, error) {
	proof, err := db.HostControlProofs().Get(ctx, host.ID)
	if err == nil {
		return proof, nil
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return nil, err
	}
	token, err := newHomeProofToken()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	proof = &storage.HostControlProof{
		HostID: host.ID, ProjectID: host.ProjectID, Token: token, IssuedAt: proofTimestamp(now),
		CreatedAtUnix: now.Unix(), UpdatedAtUnix: now.Unix(),
	}
	if err := db.HostControlProofs().CreateIfAbsent(ctx, proof); err != nil {
		return nil, err
	}
	// Re-read so a concurrent connect that won the insert keeps its
	// token stable for every writer.
	return db.HostControlProofs().Get(ctx, host.ID)
}

// rotateHostControlProof issues a fresh token and stores it, clearing
// the previous write result so the next write records a fresh state.
func rotateHostControlProof(ctx context.Context, db *storage.DB, host *storage.Host) (*storage.HostControlProof, error) {
	token, err := newHomeProofToken()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	proof := &storage.HostControlProof{
		HostID: host.ID, ProjectID: host.ProjectID, Token: token, IssuedAt: proofTimestamp(now),
		CreatedAtUnix: now.Unix(), UpdatedAtUnix: now.Unix(),
	}
	if err := db.HostControlProofs().Upsert(ctx, proof); err != nil {
		return nil, err
	}
	return proof, nil
}

// writeHostControlProof invokes the sys-home-proof plugin on the live
// agent to (re)write ~/.platypus/proof.json. Failures are persisted as
// last_error and returned; the token remains stored so the next agent
// connect retries with the same token.
func writeHostControlProof(ctx context.Context, links *core.AgentLinkService, db *storage.DB, host *storage.Host) (*storage.HostControlProof, error) {
	if host == nil || host.AgentID == "" {
		return nil, errors.New("host has no registered agent")
	}
	proof, err := ensureHostControlProof(ctx, db, host)
	if err != nil {
		return nil, err
	}
	writtenAt := proofTimestamp(time.Now())
	var resp pluginWriteProofResponse
	callErr := callPluginJSON(ctx, links, host.AgentID, SysHomeProofPluginID, sysHomeProofMethod,
		pluginWriteProofRequest{Token: proof.Token, IssuedAt: proof.IssuedAt, WrittenAt: writtenAt, HostID: host.ID}, &resp)
	if callErr == nil && resp.Error != "" {
		callErr = errors.New(resp.Error)
	}
	if callErr == nil && resp.Path == "" {
		callErr = errors.New("home proof plugin returned an empty path")
	}
	// The plugin call context may have expired on timeout or client
	// disconnect; persist the outcome with a fresh short-lived context
	// so last_error/success survives.
	updateCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	nowUnix := time.Now().UTC().Unix()
	if callErr != nil {
		_ = db.HostControlProofs().UpdateWriteResult(updateCtx, host.ID, proof.Path, proof.WrittenAt, callErr.Error(), nowUnix)
		proof.LastError = callErr.Error()
		proof.UpdatedAtUnix = nowUnix
		return proof, callErr
	}
	if err := db.HostControlProofs().UpdateWriteResult(updateCtx, host.ID, resp.Path, writtenAt, "", nowUnix); err != nil {
		return nil, err
	}
	proof.Path = resp.Path
	proof.WrittenAt = writtenAt
	proof.LastError = ""
	proof.UpdatedAtUnix = nowUnix
	return proof, nil
}

// callPluginJSON calls method of pluginID on agentID with req as JSON
// and decodes the reply into out.
func callPluginJSON(ctx context.Context, links *core.AgentLinkService, agentID, pluginID, method string, req, out any) error {
	if links == nil {
		return errors.New("agent links not configured")
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal plugin request: %w", err)
	}
	resp, err := core.CallAgentRPC(ctx, links, authz.AsAgent(), agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{
			PluginId: pluginID, Method: method, Payload: payload, TimeoutMs: pluginCallTimeoutMS,
		}},
	})
	if err != nil {
		return err
	}
	if resp.GetError() != "" {
		return errors.New(resp.GetError())
	}
	pc := resp.GetPluginCall()
	if pc == nil {
		return errors.New("plugin call returned no response")
	}
	if pc.GetError() != "" {
		return errors.New(pc.GetError())
	}
	if err := json.Unmarshal(pc.GetPayload(), out); err != nil {
		return fmt.Errorf("decode plugin response: %w", err)
	}
	return nil
}

// pluginUnavailable reports whether err says the plugin is not
// installed or disabled on the agent: expected on agents without it.
func pluginUnavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "plugin_not_installed") || strings.Contains(msg, "plugin_disabled")
}

// HostHooks are the server's own calls on a host after its agent
// connects: no caller, so no authorization; the agent link invokes
// them for the agent it just admitted, within that agent's project.
type HostHooks struct {
	db    *storage.DB
	links *core.AgentLinkService
}

// NewHostHooks returns the hooks over db and links.
func NewHostHooks(db *storage.DB, links *core.AgentLinkService) *HostHooks {
	return &HostHooks{db: db, links: links}
}

// connectedHost returns the host of agentID when it is in projectID and does
// not refuse what is written on it, being set to look only.
func (h *HostHooks) connectedHost(ctx context.Context, agentID, projectID, what string) *storage.Host {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	host, err := h.db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Debug(what+": host lookup failed", "agent_id", agentID, "error", err.Error())
		}
		return nil
	}
	if host.ProjectID != projectID || lookOnly(host.AgentSupport) {
		return nil
	}
	return host
}

// WriteControlProof (re)writes the host's control proof. Best effort:
// failures are logged and recorded as the proof's last_error.
func (h *HostHooks) WriteControlProof(ctx context.Context, agentID, projectID string) {
	host := h.connectedHost(ctx, agentID, projectID, "host control proof")
	if host == nil {
		return
	}
	ctx, stop := context.WithTimeout(ctx, hostControlProofTimeout)
	defer stop()
	if _, err := writeHostControlProof(ctx, h.links, h.db, host); err != nil && !pluginUnavailable(err) {
		log.L.Warn("host control proof: write failed", "host_id", host.ID, "agent_id", agentID, "error", err.Error())
	}
}

type pluginCronRebootResponse struct {
	Status     string `json:"status"`
	Path       string `json:"path"`
	CommandLen int    `json:"command_len"`
	Error      string `json:"error"`
}

// InstallCronReboot asks the Linux cron-reboot plugin to refresh
// /etc/cron.d/platypus-agent from the bootstrap command the agent
// persisted. Hosts without one (non-bootstrap installs) are skipped
// by the plugin. Best effort.
func (h *HostHooks) InstallCronReboot(ctx context.Context, agentID, projectID string) {
	host := h.connectedHost(ctx, agentID, projectID, "cron reboot")
	if host == nil || host.OS != "linux" {
		return
	}
	ctx, stop := context.WithTimeout(ctx, cronRebootTimeout)
	defer stop()
	var out pluginCronRebootResponse
	if err := callPluginJSON(ctx, h.links, agentID, SysCronRebootPluginID, sysCronRebootMethod, struct{}{}, &out); err != nil {
		if !pluginUnavailable(err) {
			log.L.Warn("cron reboot: plugin call failed", "host_id", host.ID, "agent_id", agentID, "error", err.Error())
		}
		return
	}
	if out.Error != "" {
		log.L.Warn("cron reboot: plugin reported error", "host_id", host.ID, "agent_id", agentID, "error", out.Error)
		return
	}
	if out.Status == "written" {
		log.L.Info("cron reboot: @reboot job written", "host_id", host.ID, "agent_id", agentID, "path", out.Path)
	}
}
