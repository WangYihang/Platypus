package resumable

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestParseContinuation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		in      string
		more    bool
		token   string
		done    uint64
		total   uint64
		wantErr bool
	}{
		{name: "no marker", in: `{"rows":[1,2]}`},
		{name: "not json", in: `plain text`},
		{name: "array", in: `[1,2]`},
		{name: "null marker", in: `{"continuation":null}`},
		{name: "empty token = done", in: `{"continuation":{"token":""}}`},
		{name: "numbers", in: `{"continuation":{"token":"abc","progress":{"done":3,"total":9,"note":"x"}}}`,
			more: true, token: "abc", done: 3, total: 9},
		{name: "protojson strings", in: `{"continuation":{"token":"abc","progress":{"done":"3","total":"9"}}}`,
			more: true, token: "abc", done: 3, total: 9},
		{name: "token only", in: `{"continuation":{"token":"t"}}`, more: true, token: "t"},
		{name: "malformed", in: `{"continuation":{"token":7}}`, wantErr: true},
		{name: "bad counter", in: `{"continuation":{"token":"t","progress":{"done":"x"}}}`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseContinuation([]byte(tc.in))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v", err)
			}
			if c.More() != tc.more {
				t.Fatalf("more = %v", c.More())
			}
			if tc.more && c.Token != tc.token {
				t.Fatalf("token = %q", c.Token)
			}
			if tc.done != 0 && (c.Progress == nil || c.Progress.Done != tc.done || c.Progress.Total != tc.total) {
				t.Fatalf("progress = %+v", c.Progress)
			}
		})
	}
}

func TestWithTokenAndNormalize(t *testing.T) {
	t.Parallel()
	got, err := WithToken(nil, "")
	if err != nil || string(got) != `{"continuation":{"token":""}}` {
		t.Fatalf("empty = %s, %v", got, err)
	}
	got, err = WithToken([]byte(`{"b":1,"continuation":{"token":"forged"}}`), "")
	if err != nil || string(got) != `{"b":1,"continuation":{"token":""}}` {
		t.Fatalf("strip = %s, %v", got, err)
	}
	got, err = WithToken([]byte(`{"b":1}`), "t-1")
	if err != nil || string(got) != `{"b":1,"continuation":{"token":"t-1"}}` {
		t.Fatalf("inject = %s, %v", got, err)
	}
	if _, err := NormalizeRequest([]byte(`[1]`)); !errors.Is(err, ErrRequestNotObject) {
		t.Fatalf("array err = %v", err)
	}
	if _, err := NormalizeRequest([]byte(`null`)); !errors.Is(err, ErrRequestNotObject) {
		t.Fatalf("null err = %v", err)
	}
}

func TestConfigAuditAdapter(t *testing.T) {
	t.Parallel()
	a := ConfigAuditAdapter{}
	rpc, err := a.BuildRequest([]byte(`{"auditor_ids":["shell.history"],"continuation":{"token":"forged"}}`), "")
	if err != nil {
		t.Fatal(err)
	}
	ca := rpc.GetConfigAudit()
	if ca == nil || len(ca.GetAuditorIds()) != 1 || ca.GetContinuation() == nil || ca.GetContinuation().GetToken() != "" {
		t.Fatalf("first segment = %v", ca)
	}
	// The agent bridge marshals the request with protojson: the first
	// segment must still carry an (empty) continuation object.
	b, _ := protojson.Marshal(ca)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil || top["continuation"] == nil {
		t.Fatalf("first-segment JSON = %s", b)
	}
	rpc, _ = a.BuildRequest([]byte(`{}`), "q7")
	if rpc.GetConfigAudit().GetContinuation().GetToken() != "q7" {
		t.Fatalf("token not set: %v", rpc)
	}
	if _, err := a.BuildRequest([]byte(`{"nope":1}`), ""); err == nil {
		t.Fatal("unknown field accepted")
	}

	// What the agent bridge would decode from a segmenting plugin.
	var resp v2pb.ConfigAuditResponse
	pluginJSON := `{"leaks":[{"id":"l1","risk":"high"}],"auditors":[{"id":"webapp","status":"ok"}],
		"continuation":{"token":"q8","progress":{"done":40,"total":100,"note":"/srv"}}}`
	if err := protojson.Unmarshal([]byte(pluginJSON), &resp); err != nil {
		t.Fatalf("bridge decode: %v", err)
	}
	seg, err := a.ParseResponse(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: &resp}})
	if err != nil {
		t.Fatal(err)
	}
	if !seg.Continuation.More() || seg.Continuation.Token != "q8" || seg.Continuation.Progress.Done != 40 {
		t.Fatalf("continuation = %+v", seg.Continuation)
	}
	var back v2pb.ConfigAuditResponse
	if err := protojson.Unmarshal(seg.Result, &back); err != nil || len(back.GetLeaks()) != 1 {
		t.Fatalf("result round-trip: %v %v", err, &back)
	}

	// The result is stored: no secret may be in it.
	seg, err = a.ParseResponse(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: &v2pb.ConfigAuditResponse{
		Leaks: []*v2pb.ConfigLeak{{Match: "mysql -u shop -phunter2 shop", Location: "/root/.bash_history:3"}}}}})
	if err != nil || strings.Contains(string(seg.Result), "hunter2") || !strings.Contains(string(seg.Result), "/root/.bash_history:3") {
		t.Fatalf("masked result = %s, %v", seg.Result, err)
	}

	// Bridge-level error with nothing else → plugin error.
	_, err = a.ParseResponse(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{
		ConfigAudit: &v2pb.ConfigAuditResponse{Error: "plugin_not_installed: x"}}})
	if _, ok := errors.AsType[*PluginError](err); !ok {
		t.Fatalf("err = %v", err)
	}
	// A one-shot (non-segmenting) audit completes in one segment.
	seg, err = a.ParseResponse(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{
		ConfigAudit: &v2pb.ConfigAuditResponse{Auditors: []*v2pb.AuditorResult{{Id: "env"}}}}})
	if err != nil || seg.Continuation.More() {
		t.Fatalf("one-shot = %+v, %v", seg, err)
	}
}

func TestParsePluginCallResponse(t *testing.T) {
	t.Parallel()
	seg, err := parsePluginCallResponse(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{
		PluginCall: &v2pb.PluginCallResponse{Payload: []byte(`{"n":1,"continuation":{"token":"a"}}`)}}})
	if err != nil || !seg.Continuation.More() || string(seg.Result) != `{"n":1,"continuation":{"token":"a"}}` {
		t.Fatalf("seg = %+v, %v", seg, err)
	}
	_, err = parsePluginCallResponse(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{
		PluginCall: &v2pb.PluginCallResponse{Error: "boom"}}})
	var pe *PluginError
	if !errors.As(err, &pe) || pe.Msg != "boom" {
		t.Fatalf("err = %v", err)
	}
}
