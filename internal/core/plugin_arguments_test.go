package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	capsPlugin    = "com.platypus.sys-file-caps-linux"
	systemdPlugin = "com.platypus.sys-systemd-linux"
)

func TestCheckPluginCall(t *testing.T) {
	for _, tc := range []struct {
		plugin, method, payload string
		ok                      bool
	}{
		{capsPlugin, "list_file_caps", ``, true},
		{capsPlugin, "list_file_caps", `{}`, true},
		{capsPlugin, "list_file_caps", ` {"include_allowlisted": true, "max_results": 1000000, "continuation": {"token": ""}} `, true},
		{capsPlugin, "list_file_caps", `{"roots": ["/usr/bin"]}`, false},
		{capsPlugin, "list_file_caps", `{"max_results": 1, "roots": []}`, false},
		{capsPlugin, "list_file_caps", `{"roots": null}`, false},
		{capsPlugin, "list_file_caps", `{"Roots": ["/usr/bin"]}`, false},
		{capsPlugin, "list_file_caps", `{"\u0072oots": ["/usr/bin"]}`, false},
		// The fields of a request may also come as an array, in their order.
		{capsPlugin, "list_file_caps", `[["/usr/bin"], 0, false]`, false},
		{capsPlugin, "list_file_caps", `null`, false},
		{capsPlugin, "list_file_caps", `{"max_results": 1`, false},
		{capsPlugin, "list_file_caps", `{} {"roots": ["/usr/bin"]}`, false},
		{capsPlugin, "list_file_caps", `{"max_results": 1,}`, false},

		{systemdPlugin, "list_units", `{"unit_type": "service", "limit": 200}`, true},
		{systemdPlugin, "list_units", `{"state": "active,failed", "unit_type": "*", "pattern": "ssh*"}`, true},
		{systemdPlugin, "list_units", `{"state": "", "unit_type": "", "pattern": ""}`, true},
		{systemdPlugin, "list_units", `{"pattern": "-x"}`, false},
		{systemdPlugin, "list_units", `{"state": "-x"}`, false},
		{systemdPlugin, "list_units", `{"unit_type": "-x"}`, false},
		{systemdPlugin, "list_units", `{"pattern": "\u002dx"}`, false},
		{systemdPlugin, "list_units", `{"pattern": "-x", "pattern": "ssh"}`, false},
		{systemdPlugin, "list_units", `{"pattern": "ssh", "pattern": "-x"}`, false},
		{systemdPlugin, "list_units", `{"Pattern": "-x"}`, false},
		{systemdPlugin, "list_units", `{"pattern": ["ssh"]}`, false},
		{systemdPlugin, "list_units", `{"pattern": null}`, false},
		{systemdPlugin, "list_units", `["", "", "ssh"]`, false},

		// CheckPluginCall keys on the exact id and method. A variant in
		// another spelling is not arg-checked here; it is refused by the
		// rule table (a com.platypus.sys-* id that is not exactly a listed
		// method) or, with no such prefix, never resolved to a system
		// plugin by the agent, which looks an id up by an exact match.
		{"com.platypus.SYS-file-caps-linux", "list_file_caps", `{"roots":["/usr/bin"]}`, true},
		{capsPlugin, "LIST_FILE_CAPS", `{"roots":["/usr/bin"]}`, true},
		{capsPlugin, "list_file_caps ", `{"roots":["/usr/bin"]}`, true},
		// An empty or {} payload passes: the plugin uses its own defaults.
		{capsPlugin, "list_file_caps", ``, true},
		// Others get what they are sent.
		{systemdPlugin, "show_unit", `{"name": "ssh.service"}`, true},
		{"com.example.other", "list_file_caps", `["roots"]`, true},
	} {
		err := CheckPluginCall(tc.plugin, tc.method, []byte(tc.payload))
		if _, refused := errors.AsType[*PluginArgumentError](err); refused == tc.ok || refused != (err != nil) {
			t.Errorf("%s %s: %v, want ok %v", tc.method, tc.payload, err, tc.ok)
		}
	}
}

// Whoever makes the call, the agent does not see it.
func TestCallRPCChecksPluginArguments(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := Streams(nil, authz.AsAgent()).CallRPC(ctx, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_PluginCall{
		PluginCall: &v2pb.PluginCallRequest{PluginId: capsPlugin, Method: "list_file_caps", Payload: []byte(`{"roots": ["/usr/bin"]}`)},
	}}, "c")
	_, refused := errors.AsType[*PluginArgumentError](err)
	_, notSent := errors.AsType[*link.NotSentError](err)
	if !refused || !notSent {
		t.Fatalf("err = %v, want a refusal that was not sent", err)
	}
}
