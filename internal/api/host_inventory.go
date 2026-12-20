package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// System plugins that collect host environment variables and user
// command history. The Linux ids below are the historical default and
// the mandatory-list entries; the darwin/windows variants are selected
// per host by sysEnvPluginIDForOS / sysCommandHistoryPluginIDForOS.
// Reconciled onto matching hosts and invoked automatically after each
// agent connect.
const (
	SysEnvPluginID            = "com.platypus.sys-env-linux"
	sysEnvCollectMethod       = "collect_env"
	sysEnvFilesMethod         = "collect_env_files"
	SysCommandHistoryPluginID = "com.platypus.sys-command-history-linux"
	sysCommandHistoryMethod   = "collect_history"

	sysEnvPluginDarwinID             = "com.platypus.sys-env-darwin"
	sysEnvPluginWindowsID            = "com.platypus.sys-env-windows"
	sysCommandHistoryPluginDarwinID  = "com.platypus.sys-command-history-darwin"
	sysCommandHistoryPluginWindowsID = "com.platypus.sys-command-history-windows"
)

// sysEnvPluginIDForOS and sysCommandHistoryPluginIDForOS pick the
// OS-targeted inventory collector for a host. The per-OS plugins expose
// the same RPC method names and identical JSON wire shapes as the Linux
// originals, so the collection and persistence paths below stay
// OS-agnostic once the right plugin id is chosen. An unknown or empty
// OS falls back to the Linux id (the historical default).
func sysEnvPluginIDForOS(os string) string {
	switch os {
	case "darwin":
		return sysEnvPluginDarwinID
	case "windows":
		return sysEnvPluginWindowsID
	default:
		return SysEnvPluginID
	}
}

func sysCommandHistoryPluginIDForOS(os string) string {
	switch os {
	case "darwin":
		return sysCommandHistoryPluginDarwinID
	case "windows":
		return sysCommandHistoryPluginWindowsID
	default:
		return SysCommandHistoryPluginID
	}
}

const (
	pluginCallTimeoutMS = 30_000

	envPageMaxItems   = 64
	envPageMaxBytes   = 400_000
	envMaxPages       = 64
	envMaxProcesses   = 4096
	envMaxFiles       = 2048
	envMaxPayloadByte = 16 << 20 // 16 MiB snapshot cap

	historyPageMaxEntries = 500
	historyPageMaxBytes   = 400_000
	historyMaxPages       = 200
	historyMaxEntries     = 50_000
)

// ---------- plugin wire shapes ----------

type pluginEnvProcessPage struct {
	Processes    []pluginEnvProcess `json:"processes"`
	NextAfterPID int                `json:"next_after_pid"`
	Done         bool               `json:"done"`
	Truncated    bool               `json:"truncated"`
	AgentPID     int                `json:"agent_pid"`
}

type pluginEnvProcess struct {
	PID                  int               `json:"pid"`
	PPID                 int               `json:"ppid"`
	UID                  int               `json:"uid"`
	GID                  int               `json:"gid"`
	User                 string            `json:"user"`
	Name                 string            `json:"name"`
	Cmdline              []string          `json:"cmdline"`
	Executable           string            `json:"executable"`
	Cwd                  string            `json:"cwd"`
	StartedAtUnix        int64             `json:"started_at_unix"`
	Environment          map[string]string `json:"environment"`
	EnvironmentError     string            `json:"environment_error,omitempty"`
	EnvironmentTruncated bool              `json:"environment_truncated"`
	OmittedVariables     int               `json:"omitted_variables"`
}

type pluginEnvFilePage struct {
	Files      []pluginEnvFile `json:"files"`
	NextOffset int             `json:"next_offset"`
	Total      int             `json:"total"`
	Done       bool            `json:"done"`
}

type pluginEnvFile struct {
	Path             string            `json:"path"`
	Kind             string            `json:"kind"`
	User             string            `json:"user"`
	Variables        map[string]string `json:"variables"`
	Truncated        bool              `json:"truncated"`
	OmittedVariables int               `json:"omitted_variables"`
}

type pluginHistoryEntry struct {
	User          string `json:"user"`
	Shell         string `json:"shell"`
	SourcePath    string `json:"source_path"`
	EntryIndex    int    `json:"entry_index"`
	LineNo        int    `json:"line_no"`
	TimestampUnix int64  `json:"timestamp_unix"`
	Command       string `json:"command"`
	Truncated     bool   `json:"truncated"`
}

type pluginHistoryPage struct {
	Entries      []pluginHistoryEntry `json:"entries"`
	NextCursor   string               `json:"next_cursor"`
	Done         bool                 `json:"done"`
	Truncated    bool                 `json:"truncated"`
	FilesTotal   int                  `json:"files_total"`
	FilesScanned int                  `json:"files_scanned"`
	Errors       []string             `json:"errors"`
}

// hostEnvSnapshot is the aggregated, persisted environment snapshot.
type hostEnvSnapshot struct {
	CollectedAtUnix int64              `json:"collected_at_unix"`
	Hostname        string             `json:"hostname,omitempty"`
	AgentPID        int                `json:"agent_pid,omitempty"`
	Processes       []pluginEnvProcess `json:"processes"`
	Files           []pluginEnvFile    `json:"files"`
	Truncated       bool               `json:"truncated"`
	ProcessCount    int                `json:"process_count"`
	FileCount       int                `json:"file_count"`
	VariableCount   int                `json:"variable_count"`
	Errors          []string           `json:"errors,omitempty"`
}

// ---------- plugin invocation ----------

// callPluginJSON invokes a plugin RPC on the live agent and decodes its
// JSON payload into out. Plugin-level errors (not installed, disabled,
// capability denied, wasm failure) are returned as ordinary errors.
func callPluginJSON(
	ctx context.Context,
	svc *core.AgentLinkService,
	agentID, pluginID, method string,
	req, out any,
) error {
	payload, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal plugin request: %w", err)
	}
	resp, err := core.CallAgentRPC(ctx, svc, agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{
			PluginId:  pluginID,
			Method:    method,
			Payload:   payload,
			TimeoutMs: pluginCallTimeoutMS,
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

func pluginUnavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "plugin_not_installed") ||
		strings.Contains(msg, "plugin_disabled")
}

// ---------- environment collection ----------

type envCollectState struct {
	snapshot *hostEnvSnapshot
	bytes    int
}

func (s *envCollectState) addProcessPage(pg *pluginEnvProcessPage) {
	if pg.AgentPID != 0 {
		s.snapshot.AgentPID = pg.AgentPID
	}
	if pg.Truncated {
		s.snapshot.Truncated = true
	}
	if room := envMaxProcesses - len(s.snapshot.Processes); room > 0 {
		n := len(pg.Processes)
		if n > room {
			n = room
			s.snapshot.Truncated = true
		}
		s.snapshot.Processes = append(s.snapshot.Processes, pg.Processes[:n]...)
	} else if len(pg.Processes) > 0 {
		s.snapshot.Truncated = true
	}
}

func (s *envCollectState) addFilePage(pg *pluginEnvFilePage) {
	for _, f := range pg.Files {
		if f.Truncated {
			s.snapshot.Truncated = true
		}
		if len(s.snapshot.Files) >= envMaxFiles {
			s.snapshot.Truncated = true
			continue
		}
		s.snapshot.Files = append(s.snapshot.Files, f)
	}
}

func collectEnvProcesses(
	ctx context.Context, svc *core.AgentLinkService, agentID, pluginID string, st *envCollectState,
) (bool, error) {
	afterPID := 0
	for page := 0; page < envMaxPages; page++ {
		var pg pluginEnvProcessPage
		req := map[string]any{
			"after_pid": afterPID,
			"max_items": envPageMaxItems,
			"max_bytes": envPageMaxBytes,
		}
		if err := callPluginJSON(ctx, svc, agentID, pluginID, sysEnvCollectMethod, req, &pg); err != nil {
			return false, err
		}
		data, _ := json.Marshal(&pg)
		st.bytes += len(data)
		st.addProcessPage(&pg)
		if st.bytes >= envMaxPayloadByte {
			st.snapshot.Truncated = true
			return true, nil
		}
		if pg.Done {
			return true, nil
		}
		if pg.NextAfterPID <= afterPID && len(pg.Processes) == 0 {
			st.snapshot.Truncated = true
			return true, nil
		}
		afterPID = pg.NextAfterPID
	}
	st.snapshot.Truncated = true
	return false, nil
}

func collectEnvFiles(
	ctx context.Context, svc *core.AgentLinkService, agentID, pluginID string, st *envCollectState,
) (bool, error) {
	offset := 0
	for page := 0; page < envMaxPages; page++ {
		var pg pluginEnvFilePage
		req := map[string]any{
			"offset":    offset,
			"max_items": envPageMaxItems,
			"max_bytes": envPageMaxBytes,
		}
		if err := callPluginJSON(ctx, svc, agentID, pluginID, sysEnvFilesMethod, req, &pg); err != nil {
			return false, err
		}
		data, _ := json.Marshal(&pg)
		st.bytes += len(data)
		st.addFilePage(&pg)
		if st.bytes >= envMaxPayloadByte {
			st.snapshot.Truncated = true
			return true, nil
		}
		if pg.Done {
			return true, nil
		}
		if pg.NextOffset <= offset && len(pg.Files) == 0 {
			st.snapshot.Truncated = true
			return true, nil
		}
		offset = pg.NextOffset
	}
	st.snapshot.Truncated = true
	return false, nil
}

func countSnapshotVariables(snap *hostEnvSnapshot) int {
	names := make(map[string]struct{})
	for _, p := range snap.Processes {
		for k := range p.Environment {
			names[k] = struct{}{}
		}
	}
	for _, f := range snap.Files {
		for k := range f.Variables {
			names[k] = struct{}{}
		}
	}
	return len(names)
}

func collectHostEnvironment(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*hostEnvSnapshot, error) {
	if host == nil || host.AgentID == "" {
		return nil, errors.New("host has no registered agent")
	}
	st := &envCollectState{snapshot: &hostEnvSnapshot{
		CollectedAtUnix: time.Now().UTC().Unix(),
		Hostname:        host.Hostname,
		Processes:       make([]pluginEnvProcess, 0),
		Files:           make([]pluginEnvFile, 0),
	}}
	pluginID := sysEnvPluginIDForOS(host.OS)
	if done, err := collectEnvProcesses(ctx, svc, host.AgentID, pluginID, st); err != nil {
		return nil, err
	} else if !done {
		st.snapshot.Truncated = true
	}
	if done, err := collectEnvFiles(ctx, svc, host.AgentID, pluginID, st); err != nil {
		return nil, err
	} else if !done {
		st.snapshot.Truncated = true
	}
	st.snapshot.ProcessCount = len(st.snapshot.Processes)
	st.snapshot.FileCount = len(st.snapshot.Files)
	st.snapshot.VariableCount = countSnapshotVariables(st.snapshot)
	payload, err := json.Marshal(st.snapshot)
	if err != nil {
		return nil, fmt.Errorf("marshal env snapshot: %w", err)
	}
	now := time.Now().UTC().Unix()
	if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID:          host.ID,
		ProjectID:       host.ProjectID,
		CollectedAtUnix: st.snapshot.CollectedAtUnix,
		UpdatedAtUnix:   now,
		Payload:         payload,
	}); err != nil {
		return nil, err
	}
	return st.snapshot, nil
}

// ---------- command history collection ----------

func historyRequestEntries(pg *pluginHistoryPage) []*storage.CommandHistoryEntry {
	out := make([]*storage.CommandHistoryEntry, 0, len(pg.Entries))
	for _, e := range pg.Entries {
		if e.Command == "" || e.SourcePath == "" {
			continue
		}
		out = append(out, &storage.CommandHistoryEntry{
			Username:       e.User,
			Shell:          e.Shell,
			SourcePath:     e.SourcePath,
			EntryIndex:     int64(e.EntryIndex),
			LineNo:         int64(e.LineNo),
			OccurredAtUnix: e.TimestampUnix,
			Command:        e.Command,
		})
	}
	return out
}

func collectHostCommandHistory(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (int, error) {
	if host == nil || host.AgentID == "" {
		return 0, errors.New("host has no registered agent")
	}
	nowUnix := time.Now().UTC().Unix()
	pluginID := sysCommandHistoryPluginIDForOS(host.OS)
	cursor := ""
	total := 0
	for page := 0; page < historyMaxPages; page++ {
		var pg pluginHistoryPage
		req := map[string]any{
			"cursor":      cursor,
			"max_entries": historyPageMaxEntries,
			"max_bytes":   historyPageMaxBytes,
		}
		if err := callPluginJSON(ctx, svc, host.AgentID, pluginID,
			sysCommandHistoryMethod, req, &pg); err != nil {
			return total, err
		}
		entries := historyRequestEntries(&pg)
		n, err := db.CommandHistory().UpsertEntries(ctx, host.ID, host.ProjectID, entries, nowUnix)
		if err != nil {
			return total, err
		}
		total += n
		if pg.Done {
			return total, nil
		}
		if pg.NextCursor == "" || pg.NextCursor == cursor ||
			total >= historyMaxEntries {
			log.L.Warn("host inventory: history collection stopped early",
				"host_id", host.ID, "agent_id", host.AgentID,
				"entries", total, "truncated", pg.Truncated)
			return total, nil
		}
		cursor = pg.NextCursor
	}
	log.L.Warn("host inventory: history collection hit page cap",
		"host_id", host.ID, "agent_id", host.AgentID, "entries", total)
	return total, nil
}

// ---------- automatic collection on agent connect ----------

const hostInventoryTimeout = 2 * time.Minute

// collectHostInventory runs both collectors after a link connect. It is
// best-effort: a missing plugin or an offline / non-Linux toggle never
// affects the link itself.
func (h *AgentLinkHandler) collectHostInventory(agentID, projectID string) {
	lookupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	host, err := h.db.Hosts().GetByAgentID(lookupCtx, agentID)
	cancel()
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.L.Debug("host inventory: host lookup failed",
				"agent_id", agentID, "error", err.Error())
		}
		return
	}
	if host.ProjectID != projectID {
		return
	}
	// The collectors pick the OS-targeted plugin from host.OS (env /
	// command-history variants for linux, darwin and windows). There is
	// no hard OS gate: if the chosen plugin isn't installed (e.g. a stale
	// OS column, or a host whose variant hasn't been reconciled yet) the
	// call returns plugin_not_installed, which runCollector ignores.
	runCollector := func(name string, fn func(context.Context) (int, error)) {
		ctx, stop := context.WithTimeout(context.Background(), hostInventoryTimeout)
		defer stop()
		if _, err := fn(ctx); err != nil && !pluginUnavailable(err) {
			log.L.Warn("host inventory: "+name+" collection failed",
				"host_id", host.ID, "agent_id", agentID, "error", err.Error())
		}
	}
	runCollector("environment", func(ctx context.Context) (int, error) {
		snap, err := collectHostEnvironment(ctx, h.svc, h.db, host)
		if snap == nil {
			return 0, err
		}
		return len(snap.Processes) + len(snap.Files), err
	})
	runCollector("command history", func(ctx context.Context) (int, error) {
		return collectHostCommandHistory(ctx, h.svc, h.db, host)
	})
}

// ---------- HTTP handlers ----------

type hostEnvResponse struct {
	HostID          string          `json:"host_id"`
	ProjectID       string          `json:"project_id"`
	CollectedAtUnix int64           `json:"collected_at_unix,omitempty"`
	UpdatedAtUnix   int64           `json:"updated_at_unix,omitempty"`
	Snapshot        json.RawMessage `json:"snapshot"`
}

func (h *HostsHandler) lookupHostInProject(c *gin.Context) (*storage.Host, bool) {
	host, err := h.db.Hosts().GetByID(c.Request.Context(), c.Param("hid"))
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != c.Param("pid")) {
		c.JSON(http.StatusNotFound, gin.H{"error": "host not found"})
		return nil, false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup host"})
		return nil, false
	}
	return host, true
}

func writeInventoryGatewayError(c *gin.Context, err error) {
	var notConnected *core.ErrAgentNotConnected
	if errors.As(err, &notConnected) {
		c.JSON(http.StatusNotFound, gin.H{"error": "agent not connected"})
		return
	}
	if pluginUnavailable(err) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
}

func envSnapshotResponse(host *storage.Host, snap *storage.EnvSnapshot) hostEnvResponse {
	out := hostEnvResponse{HostID: host.ID, ProjectID: host.ProjectID}
	if snap != nil {
		out.CollectedAtUnix = snap.CollectedAtUnix
		out.UpdatedAtUnix = snap.UpdatedAtUnix
		if json.Valid(snap.Payload) {
			out.Snapshot = snap.Payload
		} else {
			out.Snapshot = json.RawMessage("null")
		}
	}
	return out
}

// GetHostEnvironment handles GET /projects/:pid/hosts/:hid/env.
func (h *HostsHandler) GetHostEnvironment(c *gin.Context) {
	host, ok := h.lookupHostInProject(c)
	if !ok {
		return
	}
	snap, err := h.db.EnvSnapshots().Get(c.Request.Context(), host.ID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load environment snapshot"})
		return
	}
	if errors.Is(err, storage.ErrNotFound) {
		snap = nil
	}
	c.JSON(http.StatusOK, envSnapshotResponse(host, snap))
}

// RefreshHostEnvironment handles POST /projects/:pid/hosts/:hid/env/refresh.
func (h *HostsHandler) RefreshHostEnvironment(c *gin.Context) {
	if h.svc == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "live agent links not configured"})
		return
	}
	host, ok := h.lookupHostInProject(c)
	if !ok {
		return
	}
	if host.AgentID == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "host has no registered agent"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), hostInventoryTimeout)
	defer cancel()
	snap, err := collectHostEnvironment(ctx, h.svc, h.db, host)
	if err != nil {
		writeInventoryGatewayError(c, err)
		return
	}
	payload, err := json.Marshal(snap)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "marshal environment snapshot"})
		return
	}
	stored, err := h.db.EnvSnapshots().Get(c.Request.Context(), host.ID)
	if err != nil {
		stored = &storage.EnvSnapshot{
			HostID: host.ID, ProjectID: host.ProjectID,
			CollectedAtUnix: snap.CollectedAtUnix, UpdatedAtUnix: snap.CollectedAtUnix,
			Payload: payload,
		}
	}
	c.JSON(http.StatusOK, envSnapshotResponse(host, stored))
}

// ListHostCommandHistory handles GET /projects/:pid/hosts/:hid/command-history.
func (h *HostsHandler) ListHostCommandHistory(c *gin.Context) {
	host, ok := h.lookupHostInProject(c)
	if !ok {
		return
	}
	filter := storage.CommandHistoryFilter{
		User:   c.Query("user"),
		Shell:  c.Query("shell"),
		Query:  c.Query("q"),
		Offset: parsePositiveInt(c.Query("offset"), 0),
		Limit:  parsePositiveInt(c.Query("limit"), 200),
	}
	page, err := h.db.CommandHistory().List(c.Request.Context(), host.ID, filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list command history"})
		return
	}
	c.JSON(http.StatusOK, page)
}

func parsePositiveInt(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

// RefreshHostCommandHistory handles
// POST /projects/:pid/hosts/:hid/command-history/refresh.
func (h *HostsHandler) RefreshHostCommandHistory(c *gin.Context) {
	if h.svc == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "live agent links not configured"})
		return
	}
	host, ok := h.lookupHostInProject(c)
	if !ok {
		return
	}
	if host.AgentID == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "host has no registered agent"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), hostInventoryTimeout)
	defer cancel()
	recorded, err := collectHostCommandHistory(ctx, h.svc, h.db, host)
	if err != nil {
		writeInventoryGatewayError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"recorded": recorded})
}
