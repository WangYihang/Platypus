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

// envPlugins and historyPlugins map a host OS to its collector; ""
// is any other or unknown OS, which gets the Linux one.
var (
	envPlugins = map[string]string{
		"": EnvPluginID, "darwin": EnvPluginDarwinID, "windows": EnvPluginWindowsID,
	}
	historyPlugins = map[string]string{
		"": HistoryPluginID, "darwin": HistoryPluginDarwinID, "windows": HistoryPluginWindowsID,
	}
)

// pluginForOS picks os's entry of plugins, else the "" entry.
func pluginForOS(plugins map[string]string, os string) string {
	if id, ok := plugins[os]; ok {
		return id
	}
	return plugins[""]
}

// EnvPluginFor is the environment collector for a host OS.
func EnvPluginFor(os string) string { return pluginForOS(envPlugins, os) }

// HistoryPluginFor is the command history collector for a host OS.
func HistoryPluginFor(os string) string { return pluginForOS(historyPlugins, os) }

const (
	pluginCallTimeoutMS = 30_000

	envPageMaxItems = 64
	envPageMaxBytes = 400_000
	// envMaxPages bounds the round trips of one listing (processes or
	// files). 4096 processes at 64 per page take 64 pages, and since a
	// process that does not fit a page is split across pages (#521),
	// large ones take more: 16 MiB of them is about 42 full pages. 128
	// leaves the process and snapshot caps as the limits that bind;
	// memory is bounded by envMaxPayloadByte either way.
	envMaxPages       = 128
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
	// Errors notes the processes the page skipped or could not finish
	// (#511).
	Errors []string `json:"errors,omitempty"`
	// Continuation is set when the page ends inside its last process
	// (#521): the next request sends it back and the next page starts
	// with the rest of that process.
	Continuation *envContinuation `json:"continuation,omitempty"`
}

// Continuation fields: where in a process the next chunk starts.
const (
	contFieldCmdline     = "cmdline"
	contFieldEnvironment = "environment"
)

// envContinuation is where the next page resumes a process that did
// not fit the page it started on (#521). The plugin checks StartTicks
// (the process's start time) and Digest (of its command line and
// environment) before continuing, so a process that exited, a reused
// pid or a rewritten command line ends the sequence instead of being
// stitched on.
type envContinuation struct {
	PID        int    `json:"pid"`
	StartTicks uint64 `json:"start_ticks"`
	Digest     string `json:"digest"`
	// Field is contFieldCmdline or contFieldEnvironment; Index the
	// argument or the variable in sorted key order; Offset the byte in
	// it (in the variable's value).
	Field  string `json:"field"`
	Index  int    `json:"index"`
	Offset int    `json:"offset"`
}

// position orders continuations within one process.
func (c *envContinuation) position() []int {
	field := 0
	if c.Field == contFieldEnvironment {
		field = 1
	}
	return []int{field, c.Index, c.Offset}
}

// beyond reports whether c is the same process as prev and further on.
func (c *envContinuation) beyond(prev *envContinuation) bool {
	return c.PID == prev.PID && c.StartTicks == prev.StartTicks && c.Digest == prev.Digest &&
		slices.Compare(c.position(), prev.position()) > 0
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
	// CmdlineTruncated: the command line was not collected in full.
	// A process larger than a page arrives in chunks (#521); this is set
	// when the sequence broke off inside the command line (the process
	// exited or changed, or a page or snapshot cap was reached), and
	// EnvironmentTruncated with it, as the environment comes after.
	CmdlineTruncated     bool              `json:"cmdline_truncated,omitempty"`
	Executable           string            `json:"executable"`
	Cwd                  string            `json:"cwd"`
	StartedAtUnix        int64             `json:"started_at_unix"`
	Environment          map[string]string `json:"environment"`
	EnvironmentError     string            `json:"environment_error,omitempty"`
	EnvironmentTruncated bool              `json:"environment_truncated"`
	OmittedVariables     int               `json:"omitted_variables"`
	// Continued marks a later chunk of the process the previous page
	// ended inside (#521). Only on the wire: chunks are joined before
	// the snapshot is stored.
	Continued bool `json:"continued,omitempty"`
}

type envFilePage struct {
	Files      []EnvFile `json:"files"`
	NextOffset int       `json:"next_offset"`
	Total      int       `json:"total"`
	Done       bool      `json:"done"`
	// Errors says what could not be read. The Linux plugin does not send it.
	Errors []string `json:"errors,omitempty"`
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
	return callPluginJSON(ctx, svc, agentID, pluginID, method, pluginCallTimeoutMS, req, out)
}

func callPluginJSON(
	ctx context.Context,
	svc *core.AgentLinkService,
	agentID, pluginID, method string,
	timeoutMS uint32,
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
			TimeoutMs: timeoutMS,

			AcceptGzip: true,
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
	answer, err := pluginPayload(pc)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(answer, out); err != nil {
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

const pluginTooOld = "plugin_too_old"

// oldPlugin says it when err is that the plugin on the host does not have the
// method yet.
func oldPlugin(pluginID string, err error) error {
	if strings.HasPrefix(err.Error(), "method_not_declared") {
		return fmt.Errorf(pluginTooOld+": %s on this host does not collect this yet, install its newer version", pluginID)
	}
	return err
}

// ---------- environment collection ----------

type envCollectState struct {
	snapshot *Snapshot
	bytes    int
	// afterPID and cont are the process listing's cursor: the next
	// request asks for processes after afterPID, or for the rest of the
	// process cont names; pending is that process's index in
	// snapshot.Processes (-1 without cont).
	afterPID int
	cont     *envContinuation
	pending  int
}

func newEnvCollectState(snap *Snapshot) *envCollectState {
	return &envCollectState{snapshot: snap, pending: -1}
}

func (s *envCollectState) note(msg string) {
	s.snapshot.Errors = appendNotes(s.snapshot.Errors, []string{msg}, envMaxErrors)
}

// addProcessPage adds a page's processes, joining a continued chunk
// onto the process the last page ended inside, and moves the cursor.
// It reports whether the cursor moved forward.
func (s *envCollectState) addProcessPage(pg *envProcessPage) bool {
	if pg.AgentPID != 0 {
		s.snapshot.AgentPID = pg.AgentPID
	}
	if pg.Truncated {
		s.snapshot.Truncated = true
	}
	s.snapshot.Errors = appendNotes(s.snapshot.Errors, pg.Errors, envMaxErrors)
	sent, sentAfter := s.cont, s.afterPID
	procs, lastIdx, lastPID := s.joinChunk(pg)
	for _, p := range procs {
		if p.Continued {
			s.snapshot.Truncated = true
			s.note(fmt.Sprintf("pid %d: a continued chunk arrived with no process to continue; ignored", p.PID))
			lastIdx, lastPID = -1, p.PID
			continue
		}
		lastIdx, lastPID = s.appendProcess(p), p.PID
	}
	s.acceptContinuation(pg, sent, lastIdx, lastPID)
	if pg.NextAfterPID > s.afterPID {
		s.afterPID = pg.NextAfterPID
	}
	// Leaving a continuation behind is progress too: without it the
	// plugin must move past that pid.
	return s.afterPID > sentAfter || s.cont != nil || sent != nil
}

// appendProcess adds p under the process cap; returns its index, or -1
// when the cap dropped it.
func (s *envCollectState) appendProcess(p EnvProcess) int {
	if len(s.snapshot.Processes) >= envMaxProcesses {
		s.snapshot.Truncated = true
		return -1
	}
	s.snapshot.Processes = append(s.snapshot.Processes, p)
	return len(s.snapshot.Processes) - 1
}

// joinChunk joins the page's leading chunk onto the process the last
// page ended inside. It returns the page's other processes, and the
// index and pid of the last process added so far (-1, 0 if none). A
// page that does not start with that chunk breaks the sequence.
func (s *envCollectState) joinChunk(pg *envProcessPage) ([]EnvProcess, int, int) {
	sent := s.cont
	if sent == nil {
		return pg.Processes, -1, 0
	}
	if len(pg.Processes) == 0 || !pg.Processes[0].Continued || pg.Processes[0].PID != sent.PID {
		s.breakOff("the agent did not send the rest of it", pg.Errors)
		return pg.Processes, -1, 0
	}
	idx := s.pending
	joinProcessChunk(&s.snapshot.Processes[idx], &pg.Processes[0], sent)
	s.cont, s.pending = nil, -1
	return pg.Processes[1:], idx, sent.PID
}

// joinProcessChunk appends chunk to dst. An argument or value the last
// page cut continues with the chunk's first piece of it.
func joinProcessChunk(dst, chunk *EnvProcess, sent *envContinuation) {
	args := chunk.Cmdline
	if sent.Field == contFieldCmdline && sent.Offset > 0 && len(args) > 0 && len(dst.Cmdline) > 0 {
		dst.Cmdline[len(dst.Cmdline)-1] += args[0]
		args = args[1:]
	}
	dst.Cmdline = append(dst.Cmdline, args...)
	if len(chunk.Environment) > 0 && dst.Environment == nil {
		dst.Environment = make(map[string]string, len(chunk.Environment))
	}
	// Variables come in key order and only the one a page cut appears
	// in two chunks, so appending joins it and adds the others.
	for k, v := range chunk.Environment {
		dst.Environment[k] += v
	}
	dst.OmittedVariables += chunk.OmittedVariables
	dst.EnvironmentTruncated = dst.EnvironmentTruncated || chunk.EnvironmentTruncated
}

// acceptContinuation takes the page's continuation as the cursor if it
// is valid: it names the page's last process, which was kept, and
// moves forward. Otherwise that process is kept as received and marked
// incomplete.
func (s *envCollectState) acceptContinuation(pg *envProcessPage, sent *envContinuation, lastIdx, lastPID int) {
	c := pg.Continuation
	if c == nil {
		return
	}
	if lastIdx < 0 {
		// The process cap dropped it, or there was none to continue.
		s.snapshot.Truncated = true
		return
	}
	s.cont, s.pending = c, lastIdx
	if why := invalidContinuation(pg, sent, s.afterPID, lastPID); why != "" {
		s.breakOff("the agent's page cursor was refused ("+why+")", nil)
	}
}

// invalidContinuation says what is wrong with pg's continuation, or ""
// when it is valid. afterPID is the pid the page was asked to start
// after; lastPID the page's last process.
func invalidContinuation(pg *envProcessPage, sent *envContinuation, afterPID, lastPID int) string {
	c := pg.Continuation
	switch {
	case pg.Done:
		return "the page says the listing is done"
	case c.PID != lastPID || c.PID != pg.NextAfterPID:
		return fmt.Sprintf("it names pid %d, not the page's last process", c.PID)
	case c.Field != contFieldCmdline && c.Field != contFieldEnvironment:
		return fmt.Sprintf("unknown field %q", c.Field)
	case c.Index < 0 || c.Offset < 0:
		return "negative position"
	case sent != nil && sent.PID == c.PID:
		if !c.beyond(sent) {
			return "it does not move forward"
		}
	case c.PID <= afterPID:
		return "it does not move forward"
	}
	return ""
}

// breakOff ends the chunk sequence of the pending process: it keeps
// what arrived, marked incomplete, and notes why unless the plugin's
// notes already name the process.
func (s *envCollectState) breakOff(reason string, pluginNotes []string) {
	c := s.cont
	if c == nil {
		return
	}
	pid := c.PID
	if s.pending >= 0 {
		p := &s.snapshot.Processes[s.pending]
		pid = p.PID
		p.EnvironmentTruncated = true
		if c.Field != contFieldEnvironment {
			p.CmdlineTruncated = true
		}
	}
	s.cont, s.pending = nil, -1
	s.snapshot.Truncated = true
	prefix := fmt.Sprintf("pid %d:", pid)
	if !slices.ContainsFunc(pluginNotes, func(n string) bool { return strings.HasPrefix(n, prefix) }) {
		s.note(fmt.Sprintf("%s collected in part only, %s; kept what arrived", prefix, reason))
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
	s.snapshot.Errors = appendNotes(s.snapshot.Errors, pg.Errors, envMaxErrors)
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
	for page := 0; page < envMaxPages; page++ {
		var pg envProcessPage
		req := map[string]any{
			"after_pid": st.afterPID,
			"max_items": envPageMaxItems,
			"max_bytes": envPageMaxBytes,
		}
		if st.cont != nil {
			req["continuation"] = st.cont
		}
		if err := CallPluginJSON(ctx, svc, agentID, pluginID, envCollectMethod, req, &pg); err != nil {
			return false, err
		}
		data, _ := json.Marshal(&pg)
		st.bytes += len(data)
		advanced := st.addProcessPage(&pg)
		if st.bytes >= envMaxPayloadByte {
			st.breakOff("the 16 MiB snapshot cap was reached", nil)
			st.snapshot.Truncated = true
			return true, nil
		}
		if pg.Done {
			return true, nil
		}
		if !advanced || (st.cont == nil && len(st.snapshot.Processes) >= envMaxProcesses) {
			st.snapshot.Truncated = true
			return true, nil
		}
	}
	st.breakOff(fmt.Sprintf("the %d-page limit was reached", envMaxPages), nil)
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
	st := newEnvCollectState(&Snapshot{
		CollectedAtUnix: time.Now().UTC().Unix(),
		Hostname:        host.Hostname,
		Processes:       make([]EnvProcess, 0),
		Files:           make([]EnvFile, 0),
	})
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
	return contentHash(&c)
}

// contentHash is the digest of v's JSON, "" when it has none.
func contentHash(v any) string {
	data, err := json.Marshal(v)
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
	recorder := db.CommandHistory().Recorder(host.ID, host.ProjectID, nowUnix)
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
			// What came before is kept.
			return res, errors.Join(err, recorder.Close(ctx, false))
		}
		res.Warnings = appendNotes(res.Warnings, pg.Errors, historyMaxWarnings)
		entries := historyRequestEntries(&pg)
		if err := recorder.Add(ctx, entries); err != nil {
			return res, err
		}
		res.Recorded += len(entries)
		if pg.Done {
			return res, recorder.Close(ctx, true)
		}
		if pg.NextCursor == "" || pg.NextCursor == cursor ||
			res.Recorded >= historyMaxEntries {
			log.L.Warn("host inventory: history collection stopped early",
				"host_id", host.ID, "agent_id", host.AgentID,
				"entries", res.Recorded, "truncated", pg.Truncated)
			return res, recorder.Close(ctx, false)
		}
		cursor = pg.NextCursor
	}
	log.L.Warn("host inventory: history collection hit page cap",
		"host_id", host.ID, "agent_id", host.AgentID, "entries", res.Recorded)
	return res, recorder.Close(ctx, false)
}
