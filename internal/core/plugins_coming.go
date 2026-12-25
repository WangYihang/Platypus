package core

import (
	"context"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The programs and files of a host are the work of plugins, which the server
// installs in the first seconds after a new agent connects. What needs one of
// them waits here for it. The agent did nothing then, so it is sent again.

const (
	// pluginWait is less than what a call has on top of its own time
	// (operations.execReplyGrace).
	pluginWait = 8 * time.Second
	pluginPoll = 250 * time.Millisecond
)

// noPlugin begins the answer of an agent without the plugin that is needed, and
// is the code of its StreamReject.
const noPlugin = string(apierror.CodePluginNotInstalled)

// PluginMissingError is the answer of an agent without the plugin that is
// needed. It did nothing.
type PluginMissingError struct {
	// Coming: the server is still installing the first plugins there.
	Coming  bool
	Message string
}

func (e *PluginMissingError) Error() string {
	if e.Coming {
		return "the host has just connected and its plugins are still being installed; nothing was done, try again in a few seconds"
	}
	return e.Message
}

var streamsOfPlugins = []v2pb.StreamType{
	v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN,
	v2pb.StreamType_STREAM_TYPE_FILE_READ, v2pb.StreamType_STREAM_TYPE_FILE_SCAN, v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE,
	v2pb.StreamType_STREAM_TYPE_FILE_WRITE,
	v2pb.StreamType_STREAM_TYPE_SSH, // refused where a terminal is
}

// lacksPlugin says that the agent did not do a call, for want of a plugin.
func lacksPlugin(resp *v2pb.RpcResponse) bool {
	for _, answer := range []interface{ GetError() string }{
		resp, resp.GetExec(), resp.GetListDir(), resp.GetStat(), resp.GetDelete(), resp.GetRename(), resp.GetMkdir(), resp.GetChmod(),
	} {
		if strings.Contains(answer.GetError(), noPlugin+": ") {
			return true
		}
	}
	return false
}

// pluginPause waits before the next try. It is false if there is none.
func pluginPause(ctx context.Context, until time.Time) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(pluginPoll):
		return time.Now().Before(until)
	}
}
