package core

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The server checks some arguments of plugins itself, as the plugin of a host
// may be of any age. CheckPluginCall is asked when a call is authorized, and
// again for everything that is sent to an agent, such as a job from the store.

// PluginArgumentError is a request that the server does not send to a plugin.
type PluginArgumentError struct{ Msg string }

func (e *PluginArgumentError) Error() string { return e.Msg }

// argumentRule says what is wrong with the value of a field, or "".
type argumentRule func(value json.RawMessage) string

// pluginArguments has the checked fields by plugin, method and name.
var pluginArguments = map[string]map[string]map[string]argumentRule{
	"com.platypus.sys-file-caps-linux": {"list_file_caps": {"roots": notTaken}},
	"com.platypus.sys-systemd-linux": {"list_units": {
		"state": plainWord, "unit_type": plainWord, "pattern": plainWord,
	}},
}

// notTaken is for a field that nothing uses: the plugin has its own default.
func notTaken(json.RawMessage) string { return "cannot be set" }

func plainWord(value json.RawMessage) string {
	var s *string
	if json.Unmarshal(value, &s) != nil || s == nil {
		return "must be a string"
	}
	if strings.HasPrefix(*s, "-") {
		return "must not begin with -"
	}
	return ""
}

// CheckPluginCall returns a *PluginArgumentError if a plugin must not get
// payload. An unknown plugin or method is not its matter.
func CheckPluginCall(pluginID, method string, payload []byte) error {
	rules := pluginArguments[pluginID][method]
	if rules == nil || len(payload) == 0 {
		return nil
	}
	// Field by field and not into a map, which keeps one of two values.
	dec := json.NewDecoder(bytes.NewReader(payload))
	notObject := &PluginArgumentError{"the request of " + method + " must be a JSON object"}
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return notObject
	}
	for dec.More() {
		t, err := dec.Token()
		name, ok := t.(string)
		var value json.RawMessage
		if err != nil || !ok || dec.Decode(&value) != nil {
			return notObject
		}
		if field, wrong := checkArgument(rules, name, value); wrong != "" {
			return &PluginArgumentError{field + " of " + method + " " + wrong}
		}
	}
	if _, err := dec.Token(); err != nil {
		return notObject
	}
	if _, err := dec.Token(); err != io.EOF {
		return notObject
	}
	return nil
}

// checkArgument says what is wrong with the value of name, and what the field is
// called in rules: a plugin takes it in any case.
func checkArgument(rules map[string]argumentRule, name string, value json.RawMessage) (field, wrong string) {
	for field, rule := range rules {
		if !strings.EqualFold(field, name) {
			continue
		}
		if wrong := rule(value); wrong != "" {
			return field, wrong
		}
	}
	return "", ""
}

func checkRPC(req *v2pb.RpcRequest) error {
	call := req.GetPluginCall()
	if call == nil {
		return nil
	}
	return CheckPluginCall(call.GetPluginId(), call.GetMethod(), call.GetPayload())
}
