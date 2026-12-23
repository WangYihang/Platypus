// Package bridge answers the agent's typed calls with system plugins: it sends
// a request as JSON, which a plugin in any language can read, and turns the
// answer back into the proto. One file for each group of calls.
package bridge

import (
	"context"
	"encoding/json"
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// invokeJSON calls a method with req as JSON and decodes the answer into resp.
// It returns the plugin's own error as text. For a missing plugin that is
// `plugin_not_installed: <id>`, which the server and the web UI know.
func invokeJSON(ctx context.Context, reg *plugin.Registry, pluginID, method string, req, resp any) (string, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("bridge: marshal request: %w", err)
	}
	r := reg.Invoke(ctx, &v2pb.PluginCallRequest{
		PluginId: pluginID,
		Method:   method,
		Payload:  payload,
	})
	if errStr := r.GetError(); errStr != "" {
		return errStr, nil
	}
	if err := json.Unmarshal(r.GetPayload(), resp); err != nil {
		return "", fmt.Errorf("bridge: unmarshal response: %w", err)
	}
	return "", nil
}

// invokeProto is invokeJSON for proto messages. The request has snake_case
// names, as the Rust plugins expect; the answer may have either form.
var (
	protoMarshalSnakeCase = protojson.MarshalOptions{UseProtoNames: true}
	protoUnmarshalLenient = protojson.UnmarshalOptions{DiscardUnknown: true}
)

func invokeProto(ctx context.Context, reg *plugin.Registry, pluginID, method string, req, resp proto.Message) (string, error) {
	payload, err := protoMarshalSnakeCase.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("bridge: marshal protojson request: %w", err)
	}
	r := reg.Invoke(ctx, &v2pb.PluginCallRequest{
		PluginId: pluginID,
		Method:   method,
		Payload:  payload,
	})
	if errStr := r.GetError(); errStr != "" {
		return errStr, nil
	}
	if err := protoUnmarshalLenient.Unmarshal(r.GetPayload(), resp); err != nil {
		return "", fmt.Errorf("bridge: unmarshal protojson response: %w", err)
	}
	return "", nil
}
