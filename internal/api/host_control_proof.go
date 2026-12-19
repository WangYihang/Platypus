package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// System plugin + RPC that writes the host control proof file.
const (
	SysHomeProofPluginID = "com.platypus.sys-home-proof"
	sysHomeProofMethod   = "write_proof"

	hostControlProofTimeout = 30 * time.Second
	homeProofTokenBytes     = 32
)

func proofTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// pluginWriteProofRequest is the JSON shape sent to sys-home-proof's
// write_proof RPC. The plugin computes the home path itself via
// host_home_dir and writes schema 1 JSON with these values.
type pluginWriteProofRequest struct {
	Token     string `json:"token"`
	IssuedAt  string `json:"issued_at"`
	WrittenAt string `json:"written_at"`
	HostID    string `json:"host_id"`
}

// pluginWriteProofResponse is the JSON shape sys-home-proof returns.
type pluginWriteProofResponse struct {
	Path         string `json:"path"`
	BytesWritten int    `json:"bytes_written"`
	Status       string `json:"status"`
	Error        string `json:"error"`
}

// hostControlProofResponse is the HTTP shape for GET and rotate.
type hostControlProofResponse struct {
	HostID        string `json:"host_id"`
	ProjectID     string `json:"project_id"`
	Token         string `json:"token"`
	Path          string `json:"path"`
	IssuedAt      string `json:"issued_at"`
	WrittenAt     string `json:"written_at"`
	LastError     string `json:"last_error"`
	UpdatedAtUnix int64  `json:"updated_at_unix"`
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
func ensureHostControlProof(
	ctx context.Context, db *storage.DB, host *storage.Host,
) (*storage.HostControlProof, error) {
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
		HostID:        host.ID,
		ProjectID:     host.ProjectID,
		Token:         token,
		IssuedAt:      proofTimestamp(now),
		CreatedAtUnix: now.Unix(),
		UpdatedAtUnix: now.Unix(),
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
func rotateHostControlProof(
	ctx context.Context, db *storage.DB, host *storage.Host,
) (*storage.HostControlProof, error) {
	token, err := newHomeProofToken()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	proof := &storage.HostControlProof{
		HostID:        host.ID,
		ProjectID:     host.ProjectID,
		Token:         token,
		IssuedAt:      proofTimestamp(now),
		CreatedAtUnix: now.Unix(),
		UpdatedAtUnix: now.Unix(),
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
func writeHostControlProof(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*storage.HostControlProof, error) {
	if host == nil || host.AgentID == "" {
		return nil, errors.New("host has no registered agent")
	}
	proof, err := ensureHostControlProof(ctx, db, host)
	if err != nil {
		return nil, err
	}
	writtenAt := proofTimestamp(time.Now())
	var resp pluginWriteProofResponse
	callErr := callPluginJSON(ctx, svc, host.AgentID, SysHomeProofPluginID, sysHomeProofMethod,
		pluginWriteProofRequest{
			Token:     proof.Token,
			IssuedAt:  proof.IssuedAt,
			WrittenAt: writtenAt,
			HostID:    host.ID,
		}, &resp)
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
		_ = db.HostControlProofs().UpdateWriteResult(
			updateCtx, host.ID, proof.Path, proof.WrittenAt, callErr.Error(), nowUnix)
		proof.LastError = callErr.Error()
		proof.UpdatedAtUnix = nowUnix
		return proof, callErr
	}
	if err := db.HostControlProofs().UpdateWriteResult(
		updateCtx, host.ID, resp.Path, writtenAt, "", nowUnix,
	); err != nil {
		return nil, err
	}
	proof.Path = resp.Path
	proof.WrittenAt = writtenAt
	proof.LastError = ""
	proof.UpdatedAtUnix = nowUnix
	return proof, nil
}

// writeHostControlProofForAgent is the post-connect best-effort hook
// called from startHostBookkeeping after plugin reconciliation.
func (h *AgentLinkHandler) writeHostControlProofForAgent(agentID, projectID string) {
	lookupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	host, err := h.db.Hosts().GetByAgentID(lookupCtx, agentID)
	cancel()
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Debug("host control proof: host lookup failed",
				"agent_id", agentID, "error", err.Error())
		}
		return
	}
	if host.ProjectID != projectID {
		return
	}
	ctx, stop := context.WithTimeout(context.Background(), hostControlProofTimeout)
	defer stop()
	if _, err := writeHostControlProof(ctx, h.svc, h.db, host); err != nil && !pluginUnavailable(err) {
		log.L.Warn("host control proof: write failed",
			"host_id", host.ID, "agent_id", agentID, "error", err.Error())
	}
}

func controlProofResponse(host *storage.Host, proof *storage.HostControlProof) hostControlProofResponse {
	out := hostControlProofResponse{HostID: host.ID, ProjectID: host.ProjectID}
	if proof == nil {
		return out
	}
	out.Token = proof.Token
	out.Path = proof.Path
	out.IssuedAt = proof.IssuedAt
	out.WrittenAt = proof.WrittenAt
	out.LastError = proof.LastError
	out.UpdatedAtUnix = proof.UpdatedAtUnix
	return out
}

// GetHostControlProof handles GET /projects/:pid/hosts/:hid/control-proof.
func (h *HostsHandler) GetHostControlProof(c *gin.Context) {
	host, ok := h.lookupHostInProject(c)
	if !ok {
		return
	}
	proof, err := h.db.HostControlProofs().Get(c.Request.Context(), host.ID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load control proof"})
		return
	}
	if errors.Is(err, storage.ErrNotFound) {
		proof = nil
	}
	c.JSON(http.StatusOK, controlProofResponse(host, proof))
}

// RotateHostControlProof handles
// POST /projects/:pid/hosts/:hid/control-proof/rotate. It always
// persists the new token; when an agent is connected it also attempts
// an immediate write and returns the resulting state (including
// last_error if that write failed).
func (h *HostsHandler) RotateHostControlProof(c *gin.Context) {
	host, ok := h.lookupHostInProject(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), hostControlProofTimeout)
	defer cancel()
	proof, err := rotateHostControlProof(ctx, h.db, host)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "rotate control proof token"})
		return
	}
	if h.svc != nil && host.AgentID != "" {
		if _, connected := h.svc.Get(host.AgentID); connected {
			updated, writeErr := writeHostControlProof(ctx, h.svc, h.db, host)
			if writeErr != nil {
				log.L.Warn("host control proof: rotate write failed",
					"host_id", host.ID, "agent_id", host.AgentID, "error", writeErr.Error())
			}
			if updated != nil {
				proof = updated
			}
		}
	}
	c.JSON(http.StatusOK, controlProofResponse(host, proof))
}
