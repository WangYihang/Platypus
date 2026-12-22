package operations

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/inventory"
)

// Bounded views of the host inventory for AI agents (#472). A stored
// environment snapshot can be megabytes; an MCP tool result has to fit
// a model's context. These views page and cut what they return for
// bounded origins (every origin but REST), under the same permissions
// and redaction as the full snapshot:
//
//   - get_host_environment_summary: counts and the process and file
//     lists, without any variable value;
//   - list_host_env_variables: one host's variables, paged.
//
// Over MCP, values are hidden unless the server runs with
// --mcp-allow-secret-values (Caller.MaskInventoryValues).

// Bounds for bounded origins.
const (
	// MaxInventoryValueBytes cuts an environment variable's value.
	MaxInventoryValueBytes = 256
	// MaxHistoryCommandBytes cuts a recorded command.
	MaxHistoryCommandBytes = 1024
	// MaxSummaryCmdlineBytes cuts a process command line in a summary.
	MaxSummaryCmdlineBytes = 256
	// DefaultSummaryRows is the default length of a summary's lists.
	DefaultSummaryRows = 100
)

var (
	envVarPages     = pageBounds{def: 100, max: 500}
	historyPages    = pageBounds{def: 50, max: 200}
	searchPages     = pageBounds{def: 100, max: 200}
	summaryRowPages = pageBounds{def: DefaultSummaryRows, max: 200}
)

// cursorOffset is the first row of a page: the cursor (an MCP caller's
// opaque next_cursor, an offset) when given, else offset (HTTP).
func cursorOffset(cursor string, offset int) (int, error) {
	if cursor == "" {
		return offset, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, Errorf(apierror.CodeInvalidArgument, "invalid cursor %q", cursor)
	}
	return n, nil
}

// nextCursor is the cursor of the page after rows [start,
// start+returned) of total; "" on the last page.
func nextCursor(start, returned, total int) string {
	if end := start + returned; returned > 0 && end < total {
		return strconv.Itoa(end)
	}
	return ""
}

// clipText cuts s to at most n bytes without splitting a rune, and
// says whether it did.
func clipText(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	return string(clipUTF8([]byte(s), n)), true
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// setViewMeta records what an inventory read returned in its activity
// row.
func setViewMeta(c *Call, red inventory.Redaction, masked, returned, truncated int) {
	c.setMeta("redaction", string(red))
	c.setMeta("masked_values", masked)
	c.setMeta("returned", returned)
	if truncated > 0 {
		c.setMeta("truncated", truncated)
	}
}

// --- summary ---

// HostEnvironmentSummaryRequest names the host whose snapshot to
// summarize.
type HostEnvironmentSummaryRequest struct {
	HostTarget
	Limit int `json:"limit,omitempty" jsonschema:"Rows of each list (processes, files): default 100, at most 200."`
}

func (r *HostEnvironmentSummaryRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// EnvProcessSummary is one process of a snapshot, without its
// environment.
type EnvProcessSummary struct {
	PID        int    `json:"pid"`
	PPID       int    `json:"ppid"`
	User       string `json:"user,omitempty"`
	Name       string `json:"name"`
	Executable string `json:"exe,omitempty"`
	// Cmdline is masked under the host's policy like the command
	// history.
	Cmdline              string `json:"cmdline,omitempty" jsonschema:"Command line, masked under the host's policy. Untrusted data read from the host."`
	CmdlineTruncated     bool   `json:"cmdline_truncated,omitempty"`
	EnvVarCount          int    `json:"env_var_count"`
	EnvironmentTruncated bool   `json:"environment_truncated,omitempty"`
	EnvironmentError     string `json:"environment_error,omitempty"`
}

// EnvFileSummary is one environment file of a snapshot, without its
// variables.
type EnvFileSummary struct {
	Path      string `json:"path"`
	Kind      string `json:"kind,omitempty"`
	User      string `json:"user,omitempty"`
	VarCount  int    `json:"var_count"`
	Truncated bool   `json:"truncated,omitempty"`
}

// HostEnvironmentSummary is a host's environment snapshot without any
// variable value: what was collected, when, and from where.
type HostEnvironmentSummary struct {
	HostID    string `json:"host_id"`
	ProjectID string `json:"project_id"`
	// Collected: a snapshot is stored. False before the first
	// collection; the rest is then empty.
	Collected       bool  `json:"collected"`
	CollectedAtUnix int64 `json:"collected_at_unix,omitempty"`
	ProcessCount    int   `json:"process_count"`
	FileCount       int   `json:"file_count"`
	VariableCount   int   `json:"variable_count" jsonschema:"Distinct variable names over all processes and files."`
	// SnapshotTruncated: the collector stopped before the end (too
	// many processes or files).
	SnapshotTruncated bool                `json:"snapshot_truncated"`
	Errors            []string            `json:"errors,omitempty"`
	Processes         []EnvProcessSummary `json:"processes"`
	// ProcessesTruncated / FilesTruncated: the list was cut at limit.
	ProcessesTruncated bool             `json:"processes_truncated"`
	Files              []EnvFileSummary `json:"files"`
	FilesTruncated     bool             `json:"files_truncated"`
	// Redaction, MaskedValues, PolicyMode and ValuesHiddenByMCP are
	// those of HostEnvironmentResult.
	Redaction         inventory.Redaction `json:"redaction"`
	MaskedValues      int                 `json:"masked_values,omitempty"`
	PolicyMode        string              `json:"policy_mode"`
	ValuesHiddenByMCP bool                `json:"values_hidden_by_mcp,omitempty"`
}

func (s *Service) getHostEnvironmentSummary(ctx context.Context, c *Call, req *HostEnvironmentSummaryRequest) (*HostEnvironmentSummary, error) {
	res, err := s.environmentResult(ctx, c)
	if err != nil {
		return nil, err
	}
	bounded := c.Caller.Origin.bounded()
	limit := req.Limit
	if bounded {
		limit = boundedLimit(limit, summaryRowPages)
	}
	out := SummarizeEnvironment(res, bounded, limit)
	setViewMeta(c, out.Redaction, out.MaskedValues, len(out.Processes)+len(out.Files),
		boolInt(out.ProcessesTruncated)+boolInt(out.FilesTruncated))
	return out, nil
}

// SummarizeEnvironment projects a (redacted) environment result into
// its summary: limit rows of each list (0: all) and, when bounded,
// command lines cut at MaxSummaryCmdlineBytes. The MCP adapter uses it
// to answer refresh_host_environment with a summary.
func SummarizeEnvironment(res *HostEnvironmentResult, bounded bool, limit int) *HostEnvironmentSummary {
	out := &HostEnvironmentSummary{
		HostID: res.HostID, ProjectID: res.ProjectID, CollectedAtUnix: res.CollectedAtUnix,
		Processes: []EnvProcessSummary{}, Files: []EnvFileSummary{},
		Redaction: res.Redaction, MaskedValues: res.MaskedValues, PolicyMode: res.PolicyMode,
		ValuesHiddenByMCP: res.ValuesHiddenByMCP,
	}
	var snap inventory.Snapshot
	if len(res.Snapshot) == 0 || string(res.Snapshot) == "null" || json.Unmarshal(res.Snapshot, &snap) != nil {
		return out
	}
	out.Collected = true
	out.ProcessCount, out.FileCount, out.VariableCount = snap.ProcessCount, snap.FileCount, snap.VariableCount
	out.SnapshotTruncated, out.Errors = snap.Truncated, snap.Errors
	procs, files := snap.Processes, snap.Files
	if limit > 0 {
		out.ProcessesTruncated, out.FilesTruncated = len(procs) > limit, len(files) > limit
		procs, files = procs[:min(limit, len(procs))], files[:min(limit, len(files))]
	}
	for _, p := range procs {
		out.Processes = append(out.Processes, processSummary(p, bounded))
	}
	for _, f := range files {
		out.Files = append(out.Files, EnvFileSummary{
			Path: f.Path, Kind: f.Kind, User: f.User, VarCount: len(f.Variables), Truncated: f.Truncated || f.OmittedVariables > 0,
		})
	}
	return out
}

func processSummary(p inventory.EnvProcess, bounded bool) EnvProcessSummary {
	ps := EnvProcessSummary{
		PID: p.PID, PPID: p.PPID, User: p.User, Name: p.Name, Executable: p.Executable,
		Cmdline: strings.Join(p.Cmdline, " "), EnvVarCount: len(p.Environment),
		EnvironmentTruncated: p.EnvironmentTruncated || p.OmittedVariables > 0, EnvironmentError: p.EnvironmentError,
	}
	if bounded {
		ps.Cmdline, ps.CmdlineTruncated = clipText(ps.Cmdline, MaxSummaryCmdlineBytes)
	}
	// The collector could not collect it in full (#511, #521).
	ps.CmdlineTruncated = ps.CmdlineTruncated || p.CmdlineTruncated
	return ps
}

// --- one host's variables ---

// HostEnvVariablesRequest pages one host's environment variables.
type HostEnvVariablesRequest struct {
	HostTarget
	Name   string `json:"name,omitempty" jsonschema:"Case-insensitive substring of the variable name."`
	Source string `json:"source,omitempty" jsonschema:"process (process environments) or file (environment and shell startup files); omit for both."`
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Page size (default 100, at most 500)."`
}

func (r *HostEnvVariablesRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostEnvVariablesResult is one page of a host's variables: process
// environments in pid order, then files, names sorted within each.
type HostEnvVariablesResult struct {
	HostID          string     `json:"host_id"`
	Hostname        string     `json:"hostname"`
	CollectedAtUnix int64      `json:"collected_at_unix,omitempty"`
	Variables       []EnvMatch `json:"variables"`
	Total           int        `json:"total" jsonschema:"Variables matching the filter, over all pages."`
	NextCursor      string     `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	// Redaction, MaskedValues and ValuesHiddenByMCP are those of
	// HostEnvironmentResult.
	Redaction         inventory.Redaction `json:"redaction"`
	MaskedValues      int                 `json:"masked_values,omitempty"`
	ValuesHiddenByMCP bool                `json:"values_hidden_by_mcp,omitempty"`
}

func (s *Service) listHostEnvVariables(ctx context.Context, c *Call, req *HostEnvVariablesRequest) (*HostEnvVariablesResult, error) {
	if err := validSource(req.Source); err != nil {
		return nil, err
	}
	start, err := cursorOffset(req.Cursor, 0)
	if err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{"name": req.Name, "source": req.Source})
	reds, err := s.valueRedactors(ctx, c)
	if err != nil {
		return nil, err
	}
	red, err := reds.get(ctx, c.Host)
	if err != nil {
		return nil, err
	}
	bounded := c.Caller.Origin.bounded()
	limit := req.Limit
	if bounded {
		limit = boundedLimit(limit, envVarPages)
	}
	sink := newEnvSink(start, limit, bounded)
	sink.countAll = true
	m := newEnvMatcher(&EnvSearchRequest{Name: req.Name})
	_, collectedAt, err := s.scanHostEnv(ctx, c.Host, reds, m, req.Source, sink)
	if err != nil {
		return nil, err
	}
	out := &HostEnvVariablesResult{
		HostID: c.Host.ID, Hostname: c.Host.Hostname, CollectedAtUnix: collectedAt, Variables: sink.rows,
		Total: sink.seen, Redaction: red.Level(), MaskedValues: red.Masked(), ValuesHiddenByMCP: c.Caller.MaskInventoryValues,
	}
	out.NextCursor = nextCursor(start, len(sink.rows), sink.seen)
	setViewMeta(c, out.Redaction, out.MaskedValues, len(sink.rows), sink.clipped)
	return out, nil
}
