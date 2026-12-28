package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A bulk command is a stored bulk task of kind "exec": the call
// stores it, the runner (BulkTasks) sends it to each host at most once,
// and the caller waits for the task to end.

// bulkKindExec is the kind of a bulk command's task.
const bulkKindExec = "exec"

// MaxBulkExecOutputBytes caps each host's stdout and stderr in a bulk
// exec reply, and what is stored of them.
const MaxBulkExecOutputBytes = 16 * 1024

// BulkExecRequest runs one command on every agent.
type BulkExecRequest struct {
	BulkRequest
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	// Shell takes Command as a line for the shell of each host.
	Shell     bool              `json:"shell,omitempty"`
	Cwd       string            `json:"cwd,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	TimeoutMs uint32            `json:"timeout_ms,omitempty"`
	BulkTaskOptions

	// script, for the run of a script, takes Command as its text.
	script scriptRun
}

// BulkTaskOptions are what every bulk call that is stored as a task
// takes besides its own request.
type BulkTaskOptions struct {
	// Async returns as soon as the task is stored, with the task in
	// place of the replies.
	Async bool `json:"-"`
	// RetryOf is the task this call repeats (bulk_task_retry).
	RetryOf string `json:"-"`
}

// BulkExecOutput records how one host's exec output was clipped to
// MaxBulkExecOutputBytes per stream.
type BulkExecOutput struct {
	StdoutTruncated bool
	StderrTruncated bool
	// StdoutBytes / StderrBytes are the sizes of what the host sent.
	StdoutBytes int
	StderrBytes int
}

// execTask is the stored request of a bulk command. The values of its
// environment variables are the task's secrets.
type execTask struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Shell   bool     `json:"shell,omitempty"`
	// Interpreter takes Command as the text of a script (interpreters).
	Interpreter string   `json:"interpreter,omitempty"`
	Cwd         string   `json:"cwd,omitempty"`
	TimeoutMs   uint32   `json:"timeout_ms"`
	EnvNames    []string `json:"env_names,omitempty"`
}

// execAnswer is the stored result of a host that ran the command.
type execAnswer struct {
	ExitCode    int32  `json:"exit_code"`
	Stdout      []byte `json:"stdout,omitempty"`
	Stderr      []byte `json:"stderr,omitempty"`
	StdoutBytes int    `json:"stdout_bytes"`
	StderrBytes int    `json:"stderr_bytes"`
}

// on is the program and its arguments for a host.
func (t *execTask) on(h *storage.Host) (string, []string) {
	switch {
	case t.Interpreter != "":
		return t.Interpreter, interpreters[t.Interpreter](t.Command)
	case !t.Shell:
		return t.Command, t.Args
	case h.OS == "windows":
		return "cmd", []string{"/c", t.Command}
	default:
		return "sh", []string{"-c", t.Command}
	}
}

func execBulkKind(links *core.AgentLinkService) bulkKind {
	return bulkKind{
		action: authz.HostsExec, hostUser: HostUserRuns, category: storage.CategoryCommand,
		prepare: func(_ context.Context, task *storage.BulkTask, secrets string) (*bulkWork, error) {
			var (
				t   execTask
				env map[string]string
			)
			if err := json.Unmarshal([]byte(task.Request), &t); err != nil {
				return nil, errors.New("bad command request")
			}
			if t.Interpreter != "" && interpreters[t.Interpreter] == nil {
				return nil, errors.New("unknown interpreter")
			}
			if secrets != "" {
				if err := json.Unmarshal([]byte(secrets), &env); err != nil {
					return nil, errors.New("bad command environment")
				}
			}
			return &bulkWork{
				timeout: time.Duration(t.TimeoutMs)*time.Millisecond + execReplyGrace,
				run: func(ctx context.Context, h *storage.Host, as authz.HostUser, _ func(string)) bulkOutcome {
					command, args := t.on(h)
					resp, err := core.CallAgentRPC(ctx, links, as, h.AgentID, &v2pb.RpcRequest{
						Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{
							Command: command, Args: args, Cwd: t.Cwd, Env: env, TimeoutMs: t.TimeoutMs,
						}},
					})
					return execOutcome(h.AgentID, resp, err)
				},
			}, nil
		},
	}
}

// execOutcome classifies one host's answer to a command. Only an answer
// from the agent, or an error from before the request left, says for
// certain what happened; after anything else the command may have run.
func execOutcome(agentID string, resp *v2pb.RpcResponse, err error) bulkOutcome {
	if err != nil || resp == nil {
		return callFailed(agentID, err)
	}
	ex := resp.GetExec()
	switch {
	case resp.GetError() != "":
		return bulkOutcome{state: storage.BulkFailed, code: bulkCodeAgentError, err: resp.GetError()}
	case ex == nil:
		return bulkOutcome{state: storage.BulkUnknown, code: bulkCodeNoReply, err: "unexpected_response_type"}
	case ex.GetError() != "":
		return bulkOutcome{state: storage.BulkFailed, code: bulkCodeAgentError, err: ex.GetError()}
	}
	cut := clipBulkExec(ex)
	raw, err := json.Marshal(execAnswer{
		ExitCode: ex.ExitCode, Stdout: ex.Stdout, Stderr: ex.Stderr,
		StdoutBytes: cut.StdoutBytes, StderrBytes: cut.StderrBytes,
	})
	if err != nil {
		return bulkOutcome{state: storage.BulkUnknown, code: bulkCodeNoReply, err: "the answer could not be stored"}
	}
	out := bulkOutcome{state: storage.BulkSucceeded, result: string(raw)}
	if ex.ExitCode != 0 {
		out.state, out.code, out.err = storage.BulkFailed, bulkCodeExitNonzero, fmt.Sprintf("exit status %d", ex.ExitCode)
	}
	return out
}

// callFailed classifies an agent call that brought no answer.
func callFailed(agentID string, err error) bulkOutcome {
	var (
		offline *core.ErrAgentNotConnected
		unsent  *link.NotSentError
	)
	if refused, ok := errors.AsType[*core.HostUserError](err); ok {
		return bulkOutcome{state: storage.BulkFailed, code: hostUserCode(refused), err: err.Error()}
	}
	if _, missing := errors.AsType[*core.PluginMissingError](err); missing {
		return notSent(err.Error())
	}
	switch {
	case errors.As(err, &offline), errors.Is(err, cluster.ErrNotHere): // it just left another replica
		return bulkOutcome{state: storage.BulkOffline, err: offlineReplyPrefix + agentID}
	case errors.As(err, &unsent):
		return bulkOutcome{state: storage.BulkFailed, code: bulkCodeNotSent, err: err.Error()}
	case err == nil:
		err = errors.New("no response")
	}
	return bulkOutcome{state: storage.BulkUnknown, code: bulkCodeNoReply, err: err.Error()}
}

// hostUserCode is the code of a host that could not become the user.
func hostUserCode(e *core.HostUserError) string {
	if e.Code == hostuser.CodeUnsupported {
		return string(apierror.CodeNeedsAgentUpgrade)
	}
	return e.Code
}

func (s *Service) bulkExec(ctx context.Context, c *Call, req *BulkExecRequest) (*BulkResult, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	if req.Command == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "command is required")
	}
	if req.Shell && len(req.Args) > 0 {
		return nil, Errorf(apierror.CodeInvalidArgument, "with shell, command is the whole line and args must be empty")
	}
	// Every origin is bounded: one bulk call may hold up to
	// MaxBulkAgents replies in memory.
	timeout, _ := clampExecTimeout(req.TimeoutMs)
	if req.script.interpreter != "" {
		timeout = req.TimeoutMs // of a stored run, which was checked
		c.setMeta("interpreter", req.script.interpreter)
	}
	c.setCommand(req.Command, req.Args)
	if req.Shell {
		c.setMeta("shell", true)
	}
	c.setMeta("cwd", TruncateForAudit(req.Cwd, maxFolderBytes))
	c.setMeta("agents", len(req.Agents))
	c.setMeta("timeout_ms", timeout)
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	t, err := s.createBulkExec(ctx, c, req, timeout)
	if err != nil {
		return nil, err
	}
	if req.Async {
		v := s.bulkTaskView(ctx, t, map[string]string{})
		s.bulk.start(ctx, t.ID, nil)
		return &BulkResult{Task: &v}, nil
	}
	gone := s.bulk.wait(ctx, t.ID)
	if gone != nil {
		// The caller left: hosts not started yet are cancelled, running
		// ones finish and keep their result in the task.
		_, _ = s.bulk.closeQueued(ctx, storage.AllHosts(), t, storage.BulkCancelled, bulkCodeDisconnected, gone.Error(), "")
	}
	res, err := s.bulkExecReplies(context.WithoutCancel(ctx), t.ID, req.Agents, gone)
	if err != nil {
		return nil, err
	}
	countBulkExec(c, res)
	return res, nil
}

// createBulkExec stores the command as a task, with each agent once.
func (s *Service) createBulkExec(ctx context.Context, c *Call, req *BulkExecRequest, timeoutMs uint32) (*storage.BulkTask, error) {
	request, err := json.Marshal(execTask{
		Command: req.Command, Args: req.Args, Shell: req.Shell, Cwd: req.Cwd, TimeoutMs: timeoutMs,
		Interpreter: req.script.interpreter, EnvNames: slices.Sorted(maps.Keys(req.Env)),
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store task", Err: err}
	}
	var secrets []byte
	if len(req.Env) > 0 {
		if secrets, err = json.Marshal(req.Env); err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "store task", Err: err}
		}
	}
	title := req.script.title
	if title == "" {
		title = TruncateForAudit(strings.Join(append([]string{req.Command}, req.Args...), " "), 256)
	}
	return s.createBulkTask(ctx, c, &req.BulkRequest, &storage.BulkTask{
		Kind: bulkKindExec, Title: title, Request: string(request), RetryOf: req.RetryOf, ScriptID: req.script.id, NewHosts: req.script.newHosts,
	}, string(secrets), taskHosts(c.Hosts))
}

// taskHosts is hosts as a task stores them, each once, in order.
func taskHosts(hosts []*storage.Host) []*storage.BulkTaskHost {
	var out []*storage.BulkTaskHost
	seen := map[string]bool{}
	for _, h := range hosts {
		if !seen[h.AgentID] {
			seen[h.AgentID] = true
			out = append(out, &storage.BulkTaskHost{HostID: h.ID, AgentID: h.AgentID, Hostname: h.Hostname})
		}
	}
	return out
}

// createBulkTask stores t for hosts, as an authorized bulk request asks.
func (s *Service) createBulkTask(ctx context.Context, c *Call, req *BulkRequest, t *storage.BulkTask, secrets string, hosts []*storage.BulkTaskHost) (*storage.BulkTask, error) {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	t.ProjectID, t.Selector = c.Resource.ProjectID, req.Selector
	t.HostUser = s.bulk.kinds[t.Kind].hostUser.on(c.As).Name()
	t.CreatedBy, t.CreatedAt = c.Caller.UserID, time.Now().UnixMilli()
	t.TokenID = c.Caller.accessToken()
	t.MaxConcurrency = min(req.MaxConcurrency, MaxBulkAgents)
	if t.MaxConcurrency <= 0 {
		t.MaxConcurrency = defaultBulkConcurrency
	}
	if t.RetryOf != "" {
		c.setMeta("retry_of", t.RetryOf)
	}
	err := s.bulk.create(ctx, t, secrets, hosts)
	switch {
	case errors.Is(err, cryptobox.ErrKEKMissing):
		return nil, &Error{Kind: apierror.CodeNotConfigured, Msg: "tasks are stored encrypted; set " + cryptobox.EnvVar, Err: err}
	case errors.Is(err, storage.ErrBulkTaskRetrying):
		return nil, Errorf(apierror.CodeConflict, "a retry of this task is still running")
	case errors.Is(err, storage.ErrBulkTaskRetried):
		return nil, Errorf(apierror.CodeConflict, "this task was retried already; go on from that retry")
	case errors.Is(err, storage.ErrBulkTaskExists):
		return nil, &Error{Kind: apierror.CodeConflict, Msg: "id was used before", Err: err}
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store task", Err: err}
	}
	c.setMeta("task_id", t.ID)
	t.Counts, t.Codes = map[string]int{}, map[string]int{}
	for _, h := range hosts {
		t.Counts[h.State]++
		if h.Code != "" {
			t.Codes[h.Code]++
		}
	}
	return t, nil
}

// bulkExecReplies rebuilds the replies of a bulk command from its task,
// one per requested agent, repeats included. gone, when set, is why the
// call stopped waiting for hosts without an outcome.
func (s *Service) bulkExecReplies(ctx context.Context, id string, agents []string, gone error) (*BulkResult, error) {
	hosts, err := s.db.BulkTasks().Hosts(ctx, storage.AllHosts(), id, storage.BulkHostFilter{})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read task", Err: err}
	}
	byAgent := make(map[string]BulkReply, len(hosts))
	for _, h := range hosts {
		r := bulkExecReply(h)
		if h.FinishedAt == 0 && gone != nil {
			r.Err = gone.Error()
		}
		byAgent[h.AgentID] = r
	}
	out := &BulkResult{Replies: make([]BulkReply, len(agents))}
	for i, id := range agents {
		out.Replies[i] = byAgent[id]
	}
	return out, nil
}

// bulkExecReply is the reply a stored host row stands for. A host that
// is archived or rejected has no link, so it reads as offline, as it
// did before its row was stored.
func bulkExecReply(h *storage.BulkTaskHost) BulkReply {
	r := BulkReply{AgentID: h.AgentID}
	if h.Result == "" {
		r.Err = h.Error
		if h.Code == bulkCodeHostArchived || h.Code == bulkCodeHostRejected {
			r.Err = offlineReplyPrefix + h.AgentID
		}
		return r
	}
	var a execAnswer
	if err := json.Unmarshal([]byte(h.Result), &a); err != nil {
		r.Err = "the stored answer cannot be read"
		return r
	}
	r.Resp = &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{
		ExitCode: a.ExitCode, Stdout: a.Stdout, Stderr: a.Stderr,
	}}}
	r.Exec = &BulkExecOutput{
		StdoutTruncated: len(a.Stdout) < a.StdoutBytes, StderrTruncated: len(a.Stderr) < a.StderrBytes,
		StdoutBytes: a.StdoutBytes, StderrBytes: a.StderrBytes,
	}
	return r
}

// countBulkExec adds the outcomes of a bulk command to its activity row.
func countBulkExec(c *Call, res *BulkResult) {
	var ok, nonzero, failed, offline int
	for _, r := range res.Replies {
		switch {
		case isOfflineReply(r.Err):
			offline++
		case r.Err != "":
			failed++
		case r.Resp.GetExec().GetExitCode() == 0:
			ok++
		default:
			nonzero++
		}
	}
	c.setMeta("ok", ok)
	c.setMeta("nonzero", nonzero)
	c.setMeta("failed", failed)
	c.setMeta("offline", offline)
}

// offlineReplyPrefix starts BulkReply.Err for an agent that was not
// connected.
const offlineReplyPrefix = "agent_offline: "

func isOfflineReply(err string) bool {
	return strings.HasPrefix(err, offlineReplyPrefix)
}

// clipBulkExec clips ex's output in place to MaxBulkExecOutputBytes
// per stream and reports what it cut.
func clipBulkExec(ex *v2pb.ExecResponse) *BulkExecOutput {
	out := &BulkExecOutput{StdoutBytes: len(ex.Stdout), StderrBytes: len(ex.Stderr)}
	stdout := clipUTF8(ex.Stdout, MaxBulkExecOutputBytes)
	stderr := clipUTF8(ex.Stderr, MaxBulkExecOutputBytes)
	out.StdoutTruncated = ex.StdoutTruncated || len(stdout) < len(ex.Stdout)
	out.StderrTruncated = ex.StderrTruncated || len(stderr) < len(ex.Stderr)
	ex.Stdout, ex.Stderr = stdout, stderr
	return out
}
