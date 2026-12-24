package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestExecRaw(t *testing.T) {
	const bytes = "a\x00\xff"
	var ran atomic.Int32
	env := setupRPCAgent(t, "agent-raw", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		ran.Add(1)
		if raw, want := req.GetExec().GetRaw(), ran.Load() == 2; raw != want {
			t.Errorf("the agent was asked for raw=%v", raw)
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{Stdout: []byte(bytes), StderrTruncated: true}}}
	})
	exec := func(body string) (status int, text string, out execResponse) {
		resp := env.do(t, http.MethodPost, "/exec", strings.NewReader(body))
		defer func() { _ = resp.Body.Close() }()
		var raw json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, string(raw), out
	}

	if status, text, _ := exec(`{"command":"x","raw":true}`); status != http.StatusNotImplemented || !strings.Contains(text, "did not run") || ran.Load() != 0 {
		t.Errorf("an older agent: %d %s, ran %d times", status, text, ran.Load())
	}
	if status, _, out := exec(`{"command":"x"}`); status != http.StatusOK || out.Stdout != "a\x00�" || out.StdoutBase64 != nil || !out.StderrTruncated || out.StdoutTruncated {
		t.Errorf("as text: %d %+v", status, out)
	}
	if err := env.fixture.DB.Hosts().SetAgentSupport(t.Context(), "agent-raw", &plugincompat.Advertisement{Features: []string{plugincompat.FeatureExecRaw}}); err != nil {
		t.Fatal(err)
	}
	if status, _, out := exec(`{"command":"x","raw":true}`); status != http.StatusOK || string(out.StdoutBase64) != bytes || out.Stdout != "" {
		t.Errorf("raw: %d %+v", status, out)
	}
}
