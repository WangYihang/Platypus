// Package resumable runs plugin work that does not fit into one invocation, in
// segments that the server drives. docs/plugins/RESUMABLE_JOBS.md is the guide
// for authors.
//
// A plugin takes part by returning a continuation next to its result. In a
// generic plugin call it is a key of the JSON object, in a typed RPC an
// optional field (v2pb.PluginContinuation, see TypedAdapter):
//
//	request  (segment 1):  {..., "continuation": {"token": ""}}
//	request  (segment n):  {..., "continuation": {"token": "t-41"}}
//	response (more work):  {...cumulative result..., "continuation":
//	                       {"token": "t-42", "progress": {"done": 120, "total": 900, "note": "/srv"}}}
//	response (complete):   {...final result...}   // no continuation, or token ""
//
// A request without a continuation comes from a caller that sends no next
// segment: the plugin must do all the work, or say that its result is cut.
//
//   - The token is small and opaque to the server. The plugin keeps its
//     state in host_kv under it.
//   - Every segment returns the result of the whole job so far: the server
//     stores only the latest and never merges.
//   - An empty token starts a new round, without old state.
//
// The Runner keeps jobs in the database and drives them from one loop, with a
// pause after each segment. A job whose agent is offline goes on from its last
// token when the agent is back. There is at most one active job for an agent,
// plugin and method. A schedule starts a new round when it is due.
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
