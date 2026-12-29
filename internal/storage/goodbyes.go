package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/translate"
)

// EventMessagesOff is that a channel of the server no longer tells here of
// AccountEvents. No channel can leave it out: it is told where the messages went
// until now, which the channel may not know any more.
const EventMessagesOff = "account.messages_off"

// How a channel stopped to tell, as in EventAccount.Change.
const (
	ChannelDeleted    = "deleted"
	ChannelTurnedOff  = "turned_off"
	ChannelTellsLess  = "events_removed"
	ChannelNewAddress = "address_changed"
)

// Goodbye is a last message, with what a channel needs to send it. It outlives
// the channel.
type Goodbye struct {
	Channel  string             `json:"channel"` // its id
	Name     string             `json:"name"`
	Kind     string             `json:"kind"`
	Target   string             `json:"target"`
	Language translate.Language `json:"language"`
	TimeZone string             `json:"time_zone"`
	// Sealed are the settings, as alert_channels has them.
	Sealed string `json:"settings"`
	// Events are EventMessagesOff and those that the channel had yet to tell.
	Events   []GoodbyeEvent `json:"events"`
	Attempts int            `json:"attempts"`
	NextAt   int64          `json:"next_at"`

	key, raw string
}

// GoodbyeEvent is a row of event_notices.
type GoodbyeEvent struct {
	ID    string          `json:"id"`
	Event string          `json:"event"`
	At    int64           `json:"at"`
	Data  json.RawMessage `json:"data"`
}

// Silence is how a change stops the messages about accounts and rights, and who
// makes it.
type Silence struct {
	Change string
	// Removed are the events that it no longer tells, for ChannelTellsLess.
	Removed []string
	By      string
}

const (
	goodbyeKey = "goodbye:"
	// maxWaiting is how many events that wait go into a goodbye.
	maxWaiting = 200
	// goodbyesAnHour are for the changes of one channel. More changes are refused.
	goodbyesAnHour = 5
	// goodbyesLeft is the key of when each channel left one, within an hour.
	goodbyesLeft = "goodbyes_left"
)

// TellsOfAccounts reports whether w tells of any of AccountEvents.
func (w *AlertChannel) TellsOfAccounts() bool {
	return w.ProjectID == "" && w.Enabled && slices.ContainsFunc(w.Events, isAccountEvent)
}

// writeGoodbye keeps the last message of a channel, before it is changed. Without
// how there is none.
func writeGoodbye(ctx context.Context, tx *sql.Tx, channelID string, how *Silence, now time.Time) error {
	if how == nil {
		return nil
	}
	g := Goodbye{Channel: channelID, NextAt: now.UnixMilli()}
	err := tx.QueryRowContext(ctx, `SELECT name, kind, target, language, time_zone, settings FROM alert_channels WHERE id = ?`, channelID).
		Scan(&g.Name, &g.Kind, &g.Target, &g.Language, &g.TimeZone, &g.Sealed)
	if errors.Is(err, sql.ErrNoRows) { // deleted meanwhile, with a goodbye
		return nil
	}
	if err != nil {
		return err
	}
	if how.Change != ChannelDeleted { // that happens once, and is the way out for an administrator
		if err := countGoodbye(ctx, tx, channelID, now); err != nil {
			return err
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	actor, err := accountActor(ctx, tx, &Activity{}, how.By)
	if err != nil {
		return err
	}
	data, err := json.Marshal(EventData{Actor: actor, Account: &EventAccount{Channel: g.Name, Change: how.Change, Removed: how.Removed}})
	if err != nil {
		return err
	}
	g.Events = []GoodbyeEvent{{ID: id.String(), Event: EventMessagesOff, At: now.UnixMilli(), Data: data}}
	waiting, err := waitingAccountEvents(ctx, tx, channelID, how)
	if err != nil {
		return err
	}
	g.Events = append(g.Events, waiting...)
	return setState(ctx, tx, goodbyeKey+id.String(), g)
}

// GoodbyeLimitError refuses a change of a channel that would leave one last
// message too many before Until.
type GoodbyeLimitError struct{ Until time.Time }

func (e *GoodbyeLimitError) Error() string {
	return "alert_channels: too many last messages until " + e.Until.UTC().Format(time.RFC3339)
}

// countGoodbye returns a GoodbyeLimitError when there were enough.
func countGoodbye(ctx context.Context, tx *sql.Tx, channelID string, now time.Time) error {
	left := map[string][]int64{}
	if err := readState(ctx, tx, goodbyesLeft, &left); err != nil {
		return err
	}
	for id, at := range left {
		if left[id] = slices.DeleteFunc(at, func(ms int64) bool { return ms <= now.Add(-time.Hour).UnixMilli() }); len(left[id]) == 0 {
			delete(left, id)
		}
	}
	if at := left[channelID]; len(at) >= goodbyesAnHour {
		return &GoodbyeLimitError{Until: time.UnixMilli(at[0]).Add(time.Hour)}
	}
	left[channelID] = append(left[channelID], now.UnixMilli())
	return setState(ctx, tx, goodbyesLeft, left)
}

// waitingAccountEvents are those that did not arrive yet and will not.
func waitingAccountEvents(ctx context.Context, tx *sql.Tx, channelID string, how *Silence) ([]GoodbyeEvent, error) {
	of, unsent := AccountEvents, `(n.delivery_id IS NULL OR d.state = '`+DeliveryPending+`')`
	if how.Change == ChannelTellsLess { // a message that was tried already is sent again
		of, unsent = how.Removed, `n.delivery_id IS NULL`
	}
	in, args := inList(of)
	//nolint:gosec // G202: placeholders and constants only
	return queryRows(ctx, tx, `SELECT n.id, n.event, n.at, n.data FROM event_notices n LEFT JOIN alert_deliveries d ON d.id = n.delivery_id
		WHERE n.event IN (`+in+`) AND n.channel_id = ? AND `+unsent+` ORDER BY n.at, n.id`, append(args, channelID), maxWaiting,
		func(s rowScanner) (GoodbyeEvent, error) {
			var e GoodbyeEvent
			var data string
			err := s.Scan(&e.ID, &e.Event, &e.At, &data)
			e.Data = json.RawMessage(data)
			return e, err
		})
}

// DueGoodbyes are those to send now, the least tried first: one to an address that
// does not answer holds up no new one. Of each channel it is the oldest, so that
// the first address is the first to be told.
func (r *AlertsRepo) DueGoodbyes(ctx context.Context, now time.Time) ([]*Goodbye, error) {
	all, err := queryRows(ctx, r.db, `SELECT key, value FROM server_state WHERE key LIKE '`+goodbyeKey+`%' ORDER BY key`, nil, 0,
		func(s rowScanner) (*Goodbye, error) {
			g := &Goodbye{}
			if err := s.Scan(&g.key, &g.raw); err != nil {
				return nil, err
			}
			if err := json.Unmarshal([]byte(g.raw), g); err != nil {
				return nil, fmt.Errorf("server_state %s: %w", g.key, err)
			}
			return g, nil
		})
	due := slices.DeleteFunc(all, func(g *Goodbye) bool { return g.NextAt > now.UnixMilli() })
	seen := map[string]bool{}
	due = slices.DeleteFunc(due, func(g *Goodbye) bool { // in the order of their keys, which begin with the time
		later := seen[g.Channel]
		seen[g.Channel] = true
		return later
	})
	slices.SortStableFunc(due, func(a, b *Goodbye) int {
		return cmp.Or(cmp.Compare(a.Attempts, b.Attempts), cmp.Compare(a.NextAt, b.NextAt))
	})
	return due, err
}

// ClaimGoodbye counts an attempt to send g, and reports false when somebody else
// has it. Until it is ended it is due again later. last: it is the last
// attempt.
func (r *AlertsRepo) ClaimGoodbye(ctx context.Context, g *Goodbye, now time.Time) (ok, last bool, err error) {
	if last = g.Attempts >= len(deliveryRetries); !last {
		g.NextAt = now.Add(deliveryRetries[g.Attempts]).UnixMilli()
	}
	g.Attempts++
	ok, err = r.storeGoodbye(ctx, g)
	return ok, last, err
}

// PostponeGoodbye has g, which was claimed, wait until then.
func (r *AlertsRepo) PostponeGoodbye(ctx context.Context, g *Goodbye, until time.Time) error {
	g.NextAt = until.UnixMilli()
	_, err := r.storeGoodbye(ctx, g)
	return err
}

func (r *AlertsRepo) storeGoodbye(ctx context.Context, g *Goodbye) (bool, error) {
	raw, err := json.Marshal(g)
	if err != nil {
		return false, err
	}
	res, err := checkedExec(ctx, r.db, `UPDATE server_state SET value = ? WHERE key = ? AND value = ?`, string(raw), g.key, g.raw)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	g.raw = string(raw)
	return n == 1, err
}

// EndGoodbye forgets g, which arrived or never will.
func (r *AlertsRepo) EndGoodbye(ctx context.Context, g *Goodbye) error {
	_, err := checkedExec(ctx, r.db, `DELETE FROM server_state WHERE key = ?`, g.key)
	return err
}

// Settings opens those of the channel. It is ErrChannelSettings when they were
// sealed with another key.
func (g *Goodbye) Settings() (ChannelSettings, error) { return openSettings(g.Sealed) }

// Told are its events, as DeliveryEvents returns them.
func (g *Goodbye) Told() ([]ChannelEvent, error) {
	out := make([]ChannelEvent, len(g.Events))
	for i, e := range g.Events {
		out[i] = ChannelEvent{ID: e.ID, Event: e.Event, At: e.At}
		if err := json.Unmarshal(e.Data, &out[i].EventData); err != nil {
			return nil, err
		}
	}
	return out, nil
}
