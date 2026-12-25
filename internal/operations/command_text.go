package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/shellquote"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A command can hold a password. The meta of its activity row, which everyone
// with activity:read sees, has it shortened. What that leaves out is in the
// row's FullCommand, for those who may read command history.
const (
	shortTextBytes = 256
	shortArgBytes  = 64
	shortArgs      = 16
	// maxCommandBytes is how much of one command is kept.
	maxCommandBytes = 64 << 10
	// maxFolderBytes is more than any system takes as a path.
	maxFolderBytes = 32 << 10
	actionExec     = "command.exec"
)

// setCommand describes the command in the activity row.
func (c *Call) setCommand(command string, args []string) {
	c.setMeta("command", TruncateForAudit(command, shortTextBytes))
	c.setMeta("args", truncateArgsForAudit(args))
	c.keepCommand(command, args)
}

// keepCommand keeps the complete command beside the meta if that has not all of it.
func (c *Call) keepCommand(command string, args []string) {
	if TruncateForAudit(command, shortTextBytes) == command && slices.Equal(truncateArgsForAudit(args), args) {
		return
	}
	c.fullCommand = completeCommand(command, args)
}

func completeCommand(command string, args []string) string {
	line := command // alone it may be a line for a shell, which no quotes may change
	if len(args) > 0 {
		line = shellquote.Line(append([]string{command}, args...))
	}
	kept := string(clipUTF8([]byte(line), maxCommandBytes))
	if missing := len(line) - len(kept); missing > 0 {
		kept += fmt.Sprintf("… (%d bytes missing)", missing)
	}
	return kept
}

// shortenAgentError cuts the agent's error, which may repeat the command, so
// that it shows no more of it than the meta does.
func (c *Call) shortenAgentError() {
	if text, ok := c.Meta["agent_err"].(string); ok {
		c.setMeta("agent_err", TruncateForAudit(text, shortTextBytes))
	}
}

// seesCommands: the caller may read complete commands in the call's project,
// or of the whole server for a global call.
func (s *Service) seesCommands(ctx context.Context, c *Call) (bool, error) {
	ok, err := s.authz.Uses(ctx, &c.Caller.Principal, authz.InventoryHistory, c.Resource)
	if err != nil {
		return false, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	return ok, nil
}

// shortenJobs leaves of jobs that run a command what the activity log shows
// of it, unless the caller sees complete commands.
func (s *Service) shortenJobs(ctx context.Context, c *Call, jobs ...*storage.ResumableJob) error {
	ok, err := s.seesCommands(ctx, c)
	if err != nil || ok {
		return err
	}
	for _, j := range jobs {
		if short, isCommand := shortRequest(j.PluginID, j.Method, j.RequestJSON); isCommand {
			j.RequestJSON, j.Error = short, TruncateForAudit(j.Error, shortTextBytes)
		}
	}
	return nil
}

// shortenSchedules is shortenJobs for schedules.
func (s *Service) shortenSchedules(ctx context.Context, c *Call, schedules []*storage.ResumableJobSchedule) error {
	ok, err := s.seesCommands(ctx, c)
	if err != nil || ok {
		return err
	}
	for _, sc := range schedules {
		sc.RequestJSON, _ = shortRequest(sc.PluginID, sc.Method, sc.RequestJSON)
	}
	return nil
}

// shortRequest is the request of a plugin call that runs a command as its
// activity row describes it, any other as it is.
func shortRequest(pluginID, method, request string) (short string, isCommand bool) {
	rule, _ := systemPluginRule(pluginID, method)
	if rule.action != actionExec {
		return request, false
	}
	raw, err := json.Marshal(rule.described([]byte(request)))
	if err != nil {
		return "{}", true
	}
	return string(raw), true
}

// TruncateForAudit clips s to n bytes, at the end of a character, with an ellipsis.
func TruncateForAudit(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return string(clipUTF8([]byte(s), n)) + "…"
}

// truncateArgsForAudit shortens args and says how many are left out.
func truncateArgsForAudit(args []string) []string {
	shown := args[:min(len(args), shortArgs)]
	out := make([]string, len(shown), len(shown)+1)
	for i, a := range shown {
		out[i] = TruncateForAudit(a, shortArgBytes)
	}
	if more := len(args) - len(shown); more > 0 {
		out = append(out, fmt.Sprintf("… %d more", more))
	}
	return out
}
