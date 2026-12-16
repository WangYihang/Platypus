// Package resumable runs plugin work that cannot finish inside one
// invocation as a server-driven, segmented background job (#404).
//
// # Protocol
//
// A plugin opts in by returning a continuation marker next to its
// normal payload. For a generic plugin call (RpcRequest.plugin_call)
// the payload is a JSON object and the marker is its top-level
// "continuation" key:
//
//	request  (segment 1):  {...operator request..., "continuation": {"token": ""}}
//	request  (segment n):  {...operator request..., "continuation": {"token": "t-41"}}
//	response (more work):  {...cumulative result..., "continuation":
//	                          {"token": "t-42", "progress": {"done": 120, "total": 900, "note": "/srv"}}}
//	response (complete):   {...final result...}            // no continuation, or token ""
//
// Typed RPCs carry the same marker as an optional proto field
// (v2pb.PluginContinuation): ConfigAuditRequest.continuation (field 6)
// and ConfigAuditResponse.continuation (field 8). See TypedAdapter.
//
// The runner always sends a continuation object, so its presence tells
// the plugin "the caller drives continuation, you may stop early".
// A request WITHOUT one comes from a one-shot caller (the plain
// plugin_call / config-audit endpoints) that will never send a next
// segment: the plugin must then do all the work in one call (or report
// truncation in its own result).
//
// Rules a plugin author must follow:
//
//   - The token is small and opaque to the server. The plugin keeps its
//     real resume state (queues, cursors) in host_kv keyed by the token.
//   - Every segment returns the CUMULATIVE result of the whole job so
//     far. The server stores only the latest result; it never merges.
//   - An empty token starts a new round. The plugin must not resume
//     stale state in that case.
//   - A plugin that does not understand the protocol simply never
//     returns a continuation, so its job completes after one segment.
//
// # Runner
//
// The Runner persists jobs in storage.ResumableJobsRepo and drives them
// from a single ticker loop: after each segment it waits the job's
// pause (default 5 s) before invoking the next one. A job whose agent
// is offline is "paused" and resumes from its last token when the agent
// reconnects. At most one active job exists per (agent, plugin,
// method). Schedules (once / hourly / daily / weekly) start a fresh job
// (a new round, no token) for one agent or every eligible agent of a
// project when due. See docs/plugins/RESUMABLE_JOBS.md.
package resumable

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ContinuationKey is the top-level JSON key carrying the marker in
// generic plugin-call payloads.
const ContinuationKey = "continuation"

// Progress mirrors v2pb.PluginProgress.
type Progress struct {
	Done  uint64 `json:"done"`
	Total uint64 `json:"total"`
	Note  string `json:"note,omitempty"`
}

// Continuation mirrors v2pb.PluginContinuation. A nil *Continuation or
// an empty Token means "complete".
type Continuation struct {
	Token    string    `json:"token"`
	Progress *Progress `json:"progress,omitempty"`
}

// More reports whether c asks for another segment.
func (c *Continuation) More() bool { return c != nil && c.Token != "" }

// jsonUint accepts a JSON number or a decimal string: protojson
// encodes uint64 as a string, plain serde as a number.
type jsonUint uint64

func (u *jsonUint) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		b = []byte(s)
	}
	var n uint64
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("progress counter: %w", err)
	}
	*u = jsonUint(n)
	return nil
}

// ParseContinuation extracts the marker from a generic plugin
// response payload. A payload that is not a JSON object, or has no
// usable marker, yields (nil, nil): the job is complete. A marker that
// is present but malformed is an error, so a plugin bug surfaces as a
// failed job rather than a silently truncated one.
func ParseContinuation(payload []byte) (*Continuation, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(payload, &top); err != nil {
		return nil, nil //nolint:nilerr // non-object payload = plugin did not opt in
	}
	raw, ok := top[ContinuationKey]
	if !ok || string(raw) == "null" {
		return nil, nil
	}
	var wire struct {
		Token    string `json:"token"`
		Progress *struct {
			Done  jsonUint `json:"done"`
			Total jsonUint `json:"total"`
			Note  string   `json:"note"`
		} `json:"progress"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("resumable: malformed continuation: %w", err)
	}
	c := &Continuation{Token: wire.Token}
	if wire.Progress != nil {
		c.Progress = &Progress{Done: uint64(wire.Progress.Done), Total: uint64(wire.Progress.Total), Note: wire.Progress.Note}
	}
	return c, nil
}

// ErrRequestNotObject is returned when a job request is not a JSON
// object (the continuation is injected as one of its keys).
var ErrRequestNotObject = errors.New("resumable: request must be a JSON object")

// NormalizeRequest returns req as a compact JSON object, "{}" for an
// empty request. An operator-supplied "continuation" key is dropped:
// only the runner sets it.
func NormalizeRequest(req []byte) ([]byte, error) {
	if len(req) == 0 {
		return []byte("{}"), nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(req, &obj); err != nil || obj == nil {
		return nil, ErrRequestNotObject
	}
	delete(obj, ContinuationKey)
	return json.Marshal(obj)
}

// WithToken returns the generic plugin-call payload for one segment:
// the stored request plus {"continuation": {"token": token}}. The
// object is present even on the first segment (token "") so the plugin
// knows the caller drives continuation.
func WithToken(req []byte, token string) ([]byte, error) {
	norm, err := NormalizeRequest(req)
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(norm, &obj); err != nil {
		return nil, err
	}
	cont, err := json.Marshal(Continuation{Token: token})
	if err != nil {
		return nil, err
	}
	obj[ContinuationKey] = cont
	return json.Marshal(obj)
}
