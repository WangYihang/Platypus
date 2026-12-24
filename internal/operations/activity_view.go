package operations

import (
	"encoding/json"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// ActivityView is the JSON shape surfaced to API clients. Differs from
// storage.Activity in one place: Meta is parsed from the stored JSON
// string into a free-form map so frontends don't have to double-decode.
type ActivityView struct {
	ID           int64     `json:"id"`
	At           time.Time `json:"at"`
	ProjectID    *string   `json:"project_id" extensions:"x-nullable"`
	ActorType    string    `json:"actor_type"`
	ActorUser    string    `json:"actor_user,omitempty"`
	ActorIP      string    `json:"actor_ip,omitempty"`
	ActorUA      string    `json:"actor_ua,omitempty"`
	ActorTokenID string    `json:"actor_token_id,omitempty"`
	Category     string    `json:"category"`
	Action       string    `json:"action"`
	TargetType   string    `json:"target_type,omitempty"`
	TargetID     string    `json:"target_id,omitempty"`
	TargetLabel  string    `json:"target_label,omitempty"`
	Outcome      string    `json:"outcome" enums:"success,denied,error"`
	Error        string    `json:"error,omitempty"`
	DurationMs   *int64    `json:"duration_ms,omitempty"`
	RequestID    string    `json:"request_id,omitempty"`
	SessionID    string    `json:"session_id,omitempty"`
	Meta         any       `json:"meta,omitempty"`
	// FullCommand is the complete command when Meta has it shortened, up to
	// 64 KiB. Without inventory:history FullCommandHidden is set instead.
	FullCommand       string `json:"full_command,omitempty"`
	FullCommandHidden bool   `json:"full_command_hidden,omitempty"`
	// Count, FirstAt and LastAt describe coalesced read rows (#427):
	// repeated allow-listed reads by the same actor on the same host
	// and target within a short window share one row. Count is 1 and
	// FirstAt == LastAt == At on an ordinary row.
	Count   int64     `json:"count"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
	// ActorName is what to call the actor: the username of a user or of
	// an API token's owner, the host's name of an agent. It is ActorUser
	// when that no longer exists, and ActorType when there is none.
	ActorName string `json:"actor_name"`
}

// ActivityViews are the views of xs.
func ActivityViews(xs []*storage.Activity) []ActivityView {
	out := make([]ActivityView, 0, len(xs))
	for _, a := range xs {
		out = append(out, NewActivityView(a))
	}
	return out
}

// NewActivityView is a as API clients see it.
func NewActivityView(a *storage.Activity) ActivityView {
	item := ActivityView{
		ID:           a.ID,
		At:           a.At.UTC(),
		ProjectID:    a.ProjectID,
		ActorType:    a.ActorType,
		ActorUser:    a.ActorUser,
		ActorIP:      a.ActorIP,
		ActorUA:      a.ActorUA,
		ActorTokenID: a.ActorTokenID,
		Category:     a.Category,
		Action:       a.Action,
		TargetType:   a.TargetType,
		TargetID:     a.TargetID,
		TargetLabel:  a.TargetLabel,
		Outcome:      a.Outcome,
		Error:        a.Error,
		DurationMs:   a.DurationMs,
		RequestID:    a.RequestID,
		SessionID:    a.SessionID,
		Count:        activityCount(a),
		FirstAt:      a.At.UTC(),
		LastAt:       activityLastAt(a).UTC(),
		ActorName:    a.ActorName,

		FullCommand: a.FullCommand, FullCommandHidden: a.FullCommandHidden,
	}
	if a.Meta != "" {
		var decoded any
		if err := json.Unmarshal([]byte(a.Meta), &decoded); err == nil {
			item.Meta = decoded
		} else {
			// Keep the raw string so no data is lost, even on a meta we
			// somehow can't re-decode.
			item.Meta = a.Meta
		}
	}
	return item
}

// activityCount is the row's call count; rows built in memory without
// one stand for a single call.
func activityCount(a *storage.Activity) int64 {
	if a.Count < 1 {
		return 1
	}
	return a.Count
}

// activityLastAt is the latest call folded into the row, At when none.
func activityLastAt(a *storage.Activity) time.Time {
	if a.LastAt.Before(a.At) {
		return a.At
	}
	return a.LastAt
}
