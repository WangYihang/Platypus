package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Events of a project beyond alerts that channels can be told of.
const (
	EventHostPending            = "host.pending"
	EventHostApproved           = "host.approved"
	EventBulkTaskEnded          = "bulk_task.ended"
	EventTerminalOpened         = "terminal.opened"
	EventPluginInstalled        = "plugin.installed"
	EventPluginUpgraded         = "plugin.upgraded"
	EventEnrollmentTokenCreated = "enrollment_token.created"
	EventInspectionEnded        = "inspection.ended"
	// EventServerDiskLow is only for channels of the server.
	EventServerDiskLow = "server.disk_low"
)

// ChannelEvents lists them.
var ChannelEvents = []string{
	EventHostPending, EventHostApproved, EventBulkTaskEnded, EventTerminalOpened,
	EventPluginInstalled, EventPluginUpgraded, EventEnrollmentTokenCreated, EventInspectionEnded,
	EventServerDiskLow,
	EventNewAdmin, EventProtectionRemoved, EventWideToken, EventNewNetwork, EventFailedSignIns,
}

// maxMessageEvents is how many events a message has. The next ones follow
// in the next message.
const maxMessageEvents = 50

// ChannelEvent is an event in a message.
type ChannelEvent struct {
	ID string // the same for every channel and attempt
	// ProjectID is "" for one of the server itself, and for one of an older
	// server, which is of the project of its channel.
	ProjectID string
	Event     string
	At        int64 // Unix milliseconds
	EventData
}

// EventData are the fields of an event, which a webhook gets as they are
// here. They hold no command, output, secret or e-mail address and nothing
// that a person typed as a reason or description.
type EventData struct {
	Actor EventActor `json:"actor"`
	Host  *EventHost `json:"host,omitempty"`
	// Conflict: the host that waits looks like one that exists.
	Conflict bool `json:"conflict,omitempty"`
	// Automatic: the token of the host had it approved.
	Automatic bool         `json:"automatic,omitempty"`
	Task      *EventTask   `json:"task,omitempty"`
	Plugin    *EventPlugin `json:"plugin,omitempty"`
	Token     *EventToken  `json:"token,omitempty"`

	Inspection *EventInspection `json:"inspection,omitempty"`
	Disk       *EventDisk       `json:"disk,omitempty"`
	Account    *EventAccount    `json:"account,omitempty"`
}

// EventActor is who did it: a "user", also with an access token, an
// "agent" or the "system".
type EventActor struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
	// Name is absent when it may be an e-mail address. In an event about an
	// account it is there, as AccountName has it.
	Name string `json:"name,omitempty"`
}

// EventHost is the host an event is about.
type EventHost struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// EventTask is a bulk task that ended.
type EventTask struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Result string `json:"result"` // succeeded, partial, failed or cancelled
	// Hosts counts them by state.
	Hosts map[string]int `json:"hosts"`
}

// EventPlugin is a plugin that a host has now.
type EventPlugin struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	FromVersion string `json:"from_version,omitempty"`
}

// EventToken is an "enrollment_token" or an "install_command".
type EventToken struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// EventInspection is a run of an inspection that ended.
type EventInspection struct {
	ID    string `json:"id"`
	RunID string `json:"run_id"`
	Name  string `json:"name"`
	// Result is failed when the run was given up; it then has not every
	// host.
	Result string `json:"result"` // finished or failed
	Hosts  int    `json:"hosts"`
	// HostsFailed have at least one check that failed.
	HostsFailed int `json:"hosts_failed"`
	// NewlyFailed and Fixed count checks on hosts against the run before.
	NewlyFailed int `json:"newly_failed"`
	Fixed       int `json:"fixed"`
}

// EventDisk is a disk that the server writes to.
type EventDisk struct {
	// Path is a directory of the server on it.
	Path       string `json:"path"`
	Level      string `json:"level"` // low or critical
	FreeBytes  uint64 `json:"free_bytes"`
	TotalBytes uint64 `json:"total_bytes"`
}

// activityEvent returns the event that an activity row stands for, "" for
// none. Its data lack the names, and the host is only its agent.
func activityEvent(a *Activity) (event string, data EventData, agentID string) {
	if a.ProjectID == nil || *a.ProjectID == "" {
		return "", data, ""
	}
	// The row of a task that ended says "error" when no host succeeded.
	if a.Action == "bulk_task.end" {
		return EventBulkTaskEnded, EventData{Task: endedTask(a)}, ""
	}
	if a.Outcome != OutcomeSuccess {
		return "", data, ""
	}
	switch a.Action {
	case "shell.open", "ssh.shell":
		return EventTerminalOpened, data, a.TargetID
	case "plugin.install", "plugin.upgrade":
		event, data.Plugin = pluginEvent(a)
		return event, data, a.TargetID
	case "pat.issue":
		return EventEnrollmentTokenCreated, EventData{Token: &EventToken{ID: a.TargetID, Type: "enrollment_token"}}, ""
	case "install.issue":
		return EventEnrollmentTokenCreated, EventData{Token: &EventToken{ID: a.TargetID, Type: "install_command"}}, ""
	case "join_key.create":
		return EventEnrollmentTokenCreated, EventData{Token: &EventToken{ID: a.TargetID, Type: "join_key"}}, ""
	}
	return "", data, ""
}

func endedTask(a *Activity) *EventTask {
	t := &EventTask{ID: a.TargetID, Result: "partial", Hosts: map[string]int{}}
	var meta map[string]any
	_ = json.Unmarshal([]byte(a.Meta), &meta) // without it the counts are missing
	t.Kind, _ = meta["kind"].(string)
	all := 0
	for _, state := range BulkStates {
		if n, _ := meta[state].(float64); n > 0 {
			t.Hosts[state] = int(n)
			all += int(n)
		}
	}
	switch ok := t.Hosts[BulkSucceeded]; {
	case t.Hosts[BulkCancelled] > 0:
		t.Result = "cancelled"
	case ok == all:
		t.Result = "succeeded"
	case ok == 0:
		t.Result = "failed"
	}
	return t
}

// pluginEvent is "" unless the host confirmed the plugin. An install over
// another version is an upgrade.
func pluginEvent(a *Activity) (string, *EventPlugin) {
	var meta struct {
		PluginID string `json:"plugin_id"`
		Version  string `json:"version"`
		From     string `json:"from_version"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal([]byte(a.Meta), &meta); err != nil || meta.Status != "installed" {
		return "", nil
	}
	p := &EventPlugin{ID: meta.PluginID, Version: meta.Version, FromVersion: meta.From}
	if p.FromVersion == "" || p.FromVersion == p.Version {
		return EventPluginInstalled, p
	}
	return EventPluginUpgraded, p
}

// tells reports whether a may be of interest to channels.
func tells(a *Activity) bool {
	event, _, _ := activityEvent(a)
	return event != "" || len(a.Tells) > 0
}

// noteActivityEvent tells the channels of the event that a stands for.
func noteActivityEvent(ctx context.Context, tx *sql.Tx, a *Activity) error {
	for _, e := range a.Tells {
		if err := noteAccountEvent(ctx, tx, a, e); err != nil {
			return err
		}
	}
	event, data, agentID := activityEvent(a)
	if event == "" {
		return nil
	}
	return noteEvent(ctx, tx, *a.ProjectID, event, a.At, func() (EventData, error) {
		var err error
		if agentID != "" {
			if data.Host, err = eventHost(ctx, tx, *a.ProjectID, agentID); err != nil {
				return data, err
			}
		}
		data.Actor, err = activityActor(ctx, tx, a)
		return data, err
	})
}

func eventHost(ctx context.Context, tx *sql.Tx, projectID, agentID string) (*EventHost, error) {
	h := &EventHost{}
	err := tx.QueryRowContext(ctx, `SELECT id, COALESCE(NULLIF(primary_alias, ''), hostname, '') FROM hosts WHERE project_id = ? AND agent_id = ?`,
		projectID, agentID).Scan(&h.ID, &h.Name)
	if errors.Is(err, sql.ErrNoRows) { // deleted meanwhile
		return nil, nil
	}
	return h, err
}

func activityActor(ctx context.Context, tx *sql.Tx, a *Activity) (EventActor, error) {
	switch a.ActorType {
	case ActorTypeUser, ActorTypeAPIToken:
		return userActor(ctx, tx, a.ActorUser)
	}
	return EventActor{Type: a.ActorType, ID: a.ActorUser}, nil
}

func userActor(ctx context.Context, tx *sql.Tx, id string) (EventActor, error) {
	actor := EventActor{Type: "user", ID: id}
	err := tx.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, id).Scan(&actor.Name)
	if strings.Contains(actor.Name, "@") {
		actor.Name = ""
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return actor, err
}

// errNotTold is from the data of an event that is not to be told after all.
var errNotTold = errors.New("not told")

// noteEvent writes a notice for each channel of the project, or of the server,
// that wants to know. It asks for the data only if there is one.
func noteEvent(ctx context.Context, tx *sql.Tx, projectID, event string, at time.Time, data func() (EventData, error)) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM alert_channels WHERE (project_id = ? OR project_id IS NULL) AND enabled = 1 AND ',' || events || ',' LIKE ?`,
		projectID, "%,"+event+",%")
	if err != nil {
		return err
	}
	channels, err := scanStrings(rows)
	if err != nil || len(channels) == 0 {
		return err
	}
	d, err := data()
	if errors.Is(err, errNotTold) {
		return nil
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	for _, ch := range channels {
		if _, err := tx.ExecContext(ctx, `INSERT INTO event_notices (id, channel_id, project_id, event, at, data, due_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id.String(), ch, projectID, event, at.UnixMilli(), string(raw), at.UnixMilli()); err != nil {
			return err
		}
		if isAccountEvent(event) {
			if err := endMailHold(ctx, tx, ch, at); err != nil {
				return err
			}
		}
	}
	return nil
}

// noteNewHost tells that h, just inserted, waits for approval or has it.
func noteNewHost(ctx context.Context, tx *sql.Tx, h *Host) error {
	event, data := EventHostPending, EventData{
		Actor: EventActor{Type: "agent", ID: h.AgentID}, Host: &EventHost{ID: h.ID, Name: h.Hostname}, Conflict: h.ConflictHostID != "",
	}
	if h.ApprovalStatus == HostApprovalApproved {
		event, data.Actor, data.Automatic = EventHostApproved, EventActor{Type: "system"}, true
	}
	return noteEvent(ctx, tx, h.ProjectID, event, h.FirstSeenAt, func() (EventData, error) { return data, nil })
}

// noteApproved tells that a person approved the host id.
func noteApproved(ctx context.Context, tx *sql.Tx, id, byUser string, at time.Time) error {
	h, project := &EventHost{ID: id}, ""
	if err := tx.QueryRowContext(ctx, `SELECT project_id, COALESCE(NULLIF(primary_alias, ''), hostname, '') FROM hosts WHERE id = ?`, id).
		Scan(&project, &h.Name); err != nil {
		return err
	}
	return noteEvent(ctx, tx, project, EventHostApproved, at, func() (EventData, error) {
		actor, err := userActor(ctx, tx, byUser)
		return EventData{Actor: actor, Host: h}, err
	})
}

// noteInspection tells that a run, just finished, ended.
func noteInspection(ctx context.Context, tx *sql.Tx, runID string, at time.Time) error {
	run, err := scanInspectionRun(tx.QueryRowContext(ctx, `SELECT `+inspectionRunCols+` FROM inspection_runs WHERE id = ?`, runID))
	if err != nil {
		return err
	}
	e := &EventInspection{
		ID: run.InspectionID, RunID: run.ID, Name: run.Name, Result: "finished", Hosts: run.Hosts, HostsFailed: run.HostsFailed,
	}
	news := false
	if run.Error != "" {
		e.Result, news = "failed", true
	}
	for _, c := range run.Counts {
		e.NewlyFailed += c.NewlyFailed
		e.Fixed += c.Fixed
		// Also what the run before had not, as in the first run.
		news = news || c.Failed > c.StillFailing
	}
	var onlyNew bool
	if err := tx.QueryRowContext(ctx, `SELECT only_new_failures FROM inspections WHERE id = ?`, run.InspectionID).Scan(&onlyNew); err != nil {
		return err
	}
	if onlyNew && !news {
		return nil
	}
	return noteEvent(ctx, tx, run.ProjectID, EventInspectionEnded, at, func() (EventData, error) {
		data := EventData{Actor: EventActor{Type: "system"}, Inspection: e}
		var err error
		if run.StartedBy != "" {
			data.Actor, err = userActor(ctx, tx, run.StartedBy)
		}
		return data, err
	})
}

// NoteDisks tells the channels of the server of disks that get full, and stores
// told as StateDisksTold.
func (db *DB) NoteDisks(ctx context.Context, told any, disks []EventDisk, at time.Time) error {
	return inTx(ctx, db.Pool, func(tx *sql.Tx) error {
		for _, d := range disks {
			if err := noteEvent(ctx, tx, "", EventServerDiskLow, at, func() (EventData, error) {
				return EventData{Actor: EventActor{Type: "system"}, Disk: &d}, nil
			}); err != nil {
				return err
			}
		}
		return setState(ctx, tx, StateDisksTold, told)
	})
}

// DeliveryEvents returns the events of a message, the oldest first.
func (r *AlertsRepo) DeliveryEvents(ctx context.Context, deliveryID string) ([]ChannelEvent, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, project_id, event, at, data FROM event_notices WHERE delivery_id = ? ORDER BY at, id`, deliveryID)
	if err != nil {
		return nil, fmt.Errorf("event_notices: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ChannelEvent
	for rows.Next() {
		var e ChannelEvent
		var data string
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.Event, &e.At, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &e.EventData); err != nil {
			return nil, fmt.Errorf("event_notices: %s: %w", e.ID, err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// dropEvents gives up the events that wait for a channel and are not in
// keep.
func dropEvents(ctx context.Context, tx *sql.Tx, channelID string, keep []string) error {
	q, args := `DELETE FROM event_notices WHERE channel_id = ? AND delivery_id IS NULL`, []any{channelID}
	if len(keep) > 0 {
		in, names := inList(keep)
		q, args = q+` AND event NOT IN (`+in+`)`, append(args, names...)
	}
	_, err := tx.ExecContext(ctx, q, args...)
	return err
}
