// Package inventory collects a host's environment inventory and
// command history through the sys-env-linux and
// sys-command-history-linux system plugins, stores them, and applies
// the redaction policy that decides what a caller sees (#460).
//
// Who may read or refresh an inventory is decided in internal/authz;
// the operations in internal/operations combine the two.
package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// System plugins that collect host environment variables and user
// command history. The Linux ids are the historical default and the
// mandatory-list entries; the darwin and windows variants (#462) are
// picked per host by EnvPluginFor / HistoryPluginFor. All of them
// expose the same RPC methods and JSON shapes.
const (
	EnvPluginID      = "com.platypus.sys-env-linux"
	envCollectMethod = "collect_env"
	envFilesMethod   = "collect_env_files"
	HistoryPluginID  = "com.platypus.sys-command-history-linux"
	historyMethod    = "collect_history"

	EnvPluginDarwinID      = "com.platypus.sys-env-darwin"
	EnvPluginWindowsID     = "com.platypus.sys-env-windows"
	HistoryPluginDarwinID  = "com.platypus.sys-command-history-darwin"
	HistoryPluginWindowsID = "com.platypus.sys-command-history-windows"
)

// EnvPluginFor is the environment collector for a host OS; an unknown
// or empty OS gets the Linux one.
func EnvPluginFor(os string) string {
	switch os {
	case "darwin":
		return EnvPluginDarwinID
	case "windows":
		return EnvPluginWindowsID
	}
	return EnvPluginID
}

// HistoryPluginFor is the command history collector for a host OS; an
// unknown or empty OS gets the Linux one.
func HistoryPluginFor(os string) string {
	switch os {
	case "darwin":
		return HistoryPluginDarwinID
	case "windows":
		return HistoryPluginWindowsID
	}
	return HistoryPluginID
}

const (
	pluginCallTimeoutMS = 30_000

	envPageMaxItems   = 64
	envPageMaxBytes   = 400_000
	envMaxPages       = 64
	envMaxProcesses   = 4096
	envMaxFiles       = 2048
	envMaxPayloadByte = 16 << 20 // 16 MiB snapshot cap
	// envMaxErrors bounds Snapshot.Errors, the collectors' notes on
	// processes they cut or skipped (#511).
	envMaxErrors = 50

	historyPageMaxEntries = 500
	historyPageMaxBytes   = 400_000
	historyMaxPages       = 200
	historyMaxEntries     = 50_000
	// historyMaxWarnings bounds the notes kept from one collection
	// (homes and files the collector could not read, #512).
	historyMaxWarnings = 20
)

// ErrNoAgent: the host has no registered agent to collect from.
var ErrNoAgent = errors.New("host has no registered agent")

// Timeout bounds one collection (environment or history).
const Timeout = 2 * time.Minute

// ---------- plugin wire shapes ----------

type envProcessPage struct {
	Processes    []EnvProcess `json:"processes"`
	NextAfterPID int          `json:"next_after_pid"`
	Done         bool         `json:"done"`
	Truncated    bool         `json:"truncated"`
	AgentPID     int          `json:"agent_pid"`
	// Errors notes the processes the page cut or skipped (#511).
	Errors []string `json:"errors,omitempty"`
}

// EnvProcess is one process's environment as the plugin reports it.
type EnvProcess struct {
	PID     int      `json:"pid"`
	PPID    int      `json:"ppid"`
	UID     int      `json:"uid"`
	GID     int      `json:"gid"`
	User    string   `json:"user"`
	Name    string   `json:"name"`
	Cmdline []string `json:"cmdline"`
	// CmdlineTruncated: the command line alone did not fit a
	// collection page and was cut (#511).
	CmdlineTruncated     bool              `json:"cmdline_truncated,omitempty"`
	Executable           string            `json:"executable"`
	Cwd                  string            `json:"cwd"`
	StartedAtUnix        int64             `json:"started_at_unix"`
	Environment          map[string]string `json:"environment"`
	EnvironmentError     string            `json:"environment_error,omitempty"`
	EnvironmentTruncated bool              `json:"environment_truncated"`
	OmittedVariables     int               `json:"omitted_variables"`
}

type envFilePage struct {
	Files      []EnvFile `json:"files"`
	NextOffset int       `json:"next_offset"`
	Total      int       `json:"total"`
	Done       bool      `json:"done"`
}

// EnvFile is one environment or shell startup file and the variables
// parsed from it.
type EnvFile struct {
	Path             string            `json:"path"`
	Kind             string            `json:"kind"`
	User             string            `json:"user"`
	Variables        map[string]string `json:"variables"`
	Truncated        bool              `json:"truncated"`
	OmittedVariables int               `json:"omitted_variables"`
}

type historyEntry struct {
	User          string `json:"user"`
	Shell         string `json:"shell"`
	SourcePath    string `json:"source_path"`
	EntryIndex    int    `json:"entry_index"`
	LineNo        int    `json:"line_no"`
	TimestampUnix int64  `json:"timestamp_unix"`
	Command       string `json:"command"`
	Truncated     bool   `json:"truncated"`
}

type historyPage struct {
	Entries      []historyEntry `json:"entries"`
	NextCursor   string         `json:"next_cursor"`
	Done         bool           `json:"done"`
	Truncated    bool           `json:"truncated"`
	FilesTotal   int            `json:"files_total"`
	FilesScanned int            `json:"files_scanned"`
	Errors       []string       `json:"errors"`
}

// Snapshot is the aggregated, persisted environment snapshot.
type Snapshot struct {
	CollectedAtUnix int64        `json:"collected_at_unix"`
	Hostname        string       `json:"hostname,omitempty"`
	AgentPID        int          `json:"agent_pid,omitempty"`
	Processes       []EnvProcess `json:"processes"`
	Files           []EnvFile    `json:"files"`
	Truncated       bool         `json:"truncated"`
	ProcessCount    int          `json:"process_count"`
	FileCount       int          `json:"file_count"`
	VariableCount   int          `json:"variable_count"`
	Errors          []string     `json:"errors,omitempty"`
}

// ---------- plugin invocation ----------

// CallPluginJSON invokes a plugin RPC on the live agent and decodes its
// JSON payload into out. Plugin-level errors (not installed, disabled,
// capability denied, wasm failure) are returned as ordinary errors.
func CallPluginJSON(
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

// PluginUnavailable reports whether err says the collector plugin is
// not installed or disabled on the agent.
func PluginUnavailable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "plugin_not_installed") ||
		strings.Contains(msg, "plugin_disabled")
}

// ---------- environment collection ----------

type envCollectState struct {
	snapshot *Snapshot
	bytes    int
}

func (s *envCollectState) addProcessPage(pg *envProcessPage) {
	if pg.AgentPID != 0 {
		s.snapshot.AgentPID = pg.AgentPID
	}
	if pg.Truncated {
		s.snapshot.Truncated = true
	}
	s.snapshot.Errors = appendNotes(s.snapshot.Errors, pg.Errors, envMaxErrors)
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

// appendNotes adds the notes not already in dst, up to max in all.
func appendNotes(dst, notes []string, max int) []string {
	for _, n := range notes {
		if len(dst) >= max {
			break
		}
		if n != "" && !slices.Contains(dst, n) {
			dst = append(dst, n)
		}
	}
	return dst
}

func (s *envCollectState) addFilePage(pg *envFilePage) {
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
		var pg envProcessPage
		req := map[string]any{
			"after_pid": afterPID,
			"max_items": envPageMaxItems,
			"max_bytes": envPageMaxBytes,
		}
		if err := CallPluginJSON(ctx, svc, agentID, pluginID, envCollectMethod, req, &pg); err != nil {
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
		var pg envFilePage
		req := map[string]any{
			"offset":    offset,
			"max_items": envPageMaxItems,
			"max_bytes": envPageMaxBytes,
		}
		if err := CallPluginJSON(ctx, svc, agentID, pluginID, envFilesMethod, req, &pg); err != nil {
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

func countSnapshotVariables(snap *Snapshot) int {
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

// CollectEnvironment pages the host's environment through the
// sys-env-linux plugin and stores the snapshot (unredacted: redaction
// is applied when it is read, so a policy change applies to stored
// data too).
func CollectEnvironment(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (*Snapshot, error) {
	if host == nil || host.AgentID == "" {
		return nil, ErrNoAgent
	}
	st := &envCollectState{snapshot: &Snapshot{
		CollectedAtUnix: time.Now().UTC().Unix(),
		Hostname:        host.Hostname,
		Processes:       make([]EnvProcess, 0),
		Files:           make([]EnvFile, 0),
	}}
	pluginID := EnvPluginFor(host.OS)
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
		ContentHash:     ContentHash(st.snapshot),
	}); err != nil {
		return nil, err
	}
	return st.snapshot, nil
}

// ContentHash identifies a snapshot's content regardless of when it
// was collected, so an unchanged environment is not rewritten on
// every reconnect (#465). JSON encoding is deterministic here: map
// keys are sorted and the plugin pages processes in pid order.
func ContentHash(snap *Snapshot) string {
	c := *snap
	c.CollectedAtUnix = 0
	data, err := json.Marshal(&c)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// PayloadAt returns a stored snapshot payload with its
// collected_at_unix set to collectedAt. A payload kept because the
// content was unchanged still carries the time of the collection that
// wrote it; the row's time is the latest. Invalid JSON reads as null.
func PayloadAt(payload []byte, collectedAt int64) json.RawMessage {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(payload, &top); err != nil || top == nil {
		if json.Valid(payload) {
			return payload
		}
		return json.RawMessage("null")
	}
	want := strconv.FormatInt(collectedAt, 10)
	if collectedAt == 0 || string(top["collected_at_unix"]) == want {
		return payload
	}
	top["collected_at_unix"] = json.RawMessage(want)
	out, err := json.Marshal(top)
	if err != nil {
		return payload
	}
	return out
}

// ---------- command history collection ----------

func historyRequestEntries(pg *historyPage) []*storage.CommandHistoryEntry {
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

// CollectCommandHistory pages the host's shell histories through the
// sys-command-history-linux plugin into storage and returns the number
// of entries written.
func CollectCommandHistory(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (int, error) {
	res, err := CollectCommandHistoryResult(ctx, svc, db, host)
	return res.Recorded, err
}

// HistoryCollection is the outcome of one history collection.
type HistoryCollection struct {
	// Recorded is the number of entries written.
	Recorded int
	// Warnings are the collector's notes on what it could not read,
	// e.g. a home it was denied (#512); at most historyMaxWarnings.
	Warnings []string
}

// CollectCommandHistoryResult is CollectCommandHistory with the
// collector's warnings.
func CollectCommandHistoryResult(
	ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host,
) (HistoryCollection, error) {
	var res HistoryCollection
	if host == nil || host.AgentID == "" {
		return res, ErrNoAgent
	}
	nowUnix := time.Now().UTC().Unix()
	pluginID := HistoryPluginFor(host.OS)
	cursor := ""
	for page := 0; page < historyMaxPages; page++ {
		var pg historyPage
		req := map[string]any{
			"cursor":      cursor,
			"max_entries": historyPageMaxEntries,
			"max_bytes":   historyPageMaxBytes,
		}
		if err := CallPluginJSON(ctx, svc, host.AgentID, pluginID,
			historyMethod, req, &pg); err != nil {
			return res, err
		}
		res.Warnings = appendNotes(res.Warnings, pg.Errors, historyMaxWarnings)
		entries := historyRequestEntries(&pg)
		n, err := db.CommandHistory().UpsertEntries(ctx, host.ID, host.ProjectID, entries, nowUnix)
		if err != nil {
			return res, err
		}
		res.Recorded += n
		if pg.Done {
			return res, nil
		}
		if pg.NextCursor == "" || pg.NextCursor == cursor ||
			res.Recorded >= historyMaxEntries {
			log.L.Warn("host inventory: history collection stopped early",
				"host_id", host.ID, "agent_id", host.AgentID,
				"entries", res.Recorded, "truncated", pg.Truncated)
			return res, nil
		}
		cursor = pg.NextCursor
	}
	log.L.Warn("host inventory: history collection hit page cap",
		"host_id", host.ID, "agent_id", host.AgentID, "entries", res.Recorded)
	return res, nil
}
