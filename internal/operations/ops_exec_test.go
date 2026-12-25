package operations

import (
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The exit code of a command that did not run is 0, so it is never a result.
func TestACommandThatDidNotRunIsAnError(t *testing.T) {
	answer := func(why string) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{Error: why}}}
	}
	for name, c := range map[string]struct {
		answer *v2pb.RpcResponse
		want   apierror.Code
	}{
		"no such program": {answer("exec: no such file or directory"), apierror.CodeNotRun},
		"no plugin":       {answer("plugin_not_installed: com.platypus.sys-process"), apierror.CodePluginNotInstalled},
		"no answer":       {&v2pb.RpcResponse{}, apierror.CodeUpstream},
	} {
		if _, err := execAnswerOf(c.answer); KindOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
		if row, failed := dispatchReply(dispatchTarget{}, core.FanOutResult{Resp: c.answer}); !failed || row.Error == "" {
			t.Errorf("%s, sent to a session: %+v", name, row)
		}
	}
	if _, err := execAnswerOf(answer("")); err != nil {
		t.Errorf("a command that ran: %v", err)
	}
}

// Nothing ran while the plugins are installed, and the code says so. A script for
// new hosts is then tried again there (storage.keepUnsentNew).
func TestTheCodeOfAHostWithoutItsPluginsYet(t *testing.T) {
	coming := &core.PluginMissingError{Coming: true}
	if err := refusal(coming); err.Kind != apierror.CodeHostPreparing || !errors.Is(err, coming) {
		t.Errorf("got %v", err)
	}
	if out := callFailed("ag-1", coming); out.state != storage.BulkFailed || out.code != bulkCodeNotSent {
		t.Errorf("on many hosts: %+v", out)
	}
}
