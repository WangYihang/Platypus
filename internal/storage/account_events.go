package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Events about accounts and rights, only for channels of the server. They are
// written with the activity row that they are about
// (docs/design/account-messages.md).
const (
	EventNewAdmin          = "account.new_admin"
	EventProtectionRemoved = "account.protection_removed"
	EventWideToken         = "account.wide_token"
	EventNewNetwork        = "account.new_network"
	EventFailedSignIns     = "account.failed_sign_ins"
)

// AccountEvents lists them.
var AccountEvents = []string{EventNewAdmin, EventProtectionRemoved, EventWideToken, EventNewNetwork, EventFailedSignIns}

// ServerEvent reports whether only channels of the server have event.
func ServerEvent(event string) bool {
	return event == EventServerDiskLow || slices.Contains(AccountEvents, event)
}

const (
	// NetworkDays is for how long a network is known after a sign-in from it.
	NetworkDays = 90
	// WrongPasswords in a row is when the server begins to slow a user down
	// (internal/api, userFreeFailures).
	WrongPasswords = 10
	// WrongCodes in a row is when codes are locked (secondfactor.LockFor).
	WrongCodes = 5
	// toldADay is how many users a day the channels are told of for wrong
	// passwords, and as many for wrong codes. Administrators have a limit of
	// their own, or guessing at the names of others would hide them.
	toldADay       = 5
	adminsToldADay = 20
	// failuresFor is how long a failed sign-in counts.
	failuresFor = 24 * time.Hour
	// maxNetworks is how many addresses of a user are compared.
	maxNetworks = 1000
)

// What somebody else took away, as in EventAccount.Removed.
const (
	RemovedSecondFactor = "second_factor"
	RemovedPasskeys     = "passkeys"
	// RemovedPassword: an administrator has a new password.
	RemovedPassword = "password"
	// RemovedRequirement: fewer users must have a second factor. No user is named.
	RemovedRequirement = "second_factor_requirement"
)

// Rights of a token, as in EventAccount.Can.
const (
	CanManage = "manage_server"
	CanExec   = "run_commands"
	CanChange = "change_hosts"
	CanSecret = "read_secrets"
)

// AccountEvent is what an activity row tells the channels of the server.
type AccountEvent struct {
	Event   string
	Account EventAccount
	// By is the id of who did it, "" for the actor of the row.
	By string
	// Network is for EventNewNetwork. It says what counts as one network.
	Network func(address string) string
	// KnownFor is how many days the log goes back, for EventNewNetwork.
	KnownFor int
	// First: the user has never signed in before.
	First bool
	// Administrator: the failed sign-ins are of one.
	Administrator bool
}

// EventAccount is the user or the role that an event is about. It never holds a
// token, a code or a password.
type EventAccount struct {
	// ActivityID is the row of the activity log.
	ActivityID int64 `json:"activity_id"`
	// User is a name (AccountName), "" for a role that changed.
	User string `json:"user,omitempty"`
	// Role is a role with rights over the server, other than admin.
	Role string `json:"role,omitempty"`
	// Users have Role, which got such a right. They are the first ones of Count.
	Users []string `json:"users,omitempty"`
	Count int      `json:"count,omitempty"`
	// Removed has what is gone, as in RemovedSecondFactor, or is as Channel says.
	Removed []string `json:"removed,omitempty"`
	// RequiredOf is who must still have a second factor, for RemovedRequirement.
	RequiredOf string `json:"required_of,omitempty"`
	// PasswordAlone: nothing else protects the account any more.
	PasswordAlone bool `json:"password_alone,omitempty"`

	TokenName string `json:"token_name,omitempty"`
	TokenEnds string `json:"token_ends,omitempty"` // YYYY-MM-DD
	// Changed: the token was there before.
	Changed bool `json:"changed,omitempty"`
	// NewSecret: with Changed, it can do what it could, with another secret.
	NewSecret bool `json:"new_secret,omitempty"`
	// Can has what it can do, as in CanManage.
	Can []string `json:"can,omitempty"`
	// InProjects has in how many projects, for what it cannot do in all.
	InProjects map[string]int `json:"in_projects,omitempty"`

	// Method is how the user signed in.
	Method string `json:"method,omitempty"`
	// Days is for how long the network was not seen.
	Days int `json:"days,omitempty"`
	// Failures is how many failed in a row.
	Failures int `json:"failures,omitempty"`
	// RightPassword: the codes were wrong, but the password was right.
	RightPassword bool `json:"right_password,omitempty"`
	// NoCode: with RightPassword, no code was given at all.
	NoCode bool `json:"no_code,omitempty"`
	// LastToday: no more such messages until the next day in UTC.
	LastToday bool `json:"last_today,omitempty"`

	Network *EventNetwork `json:"network,omitempty"`

	// Channel is the name of one that stops to tell, and Change how. Removed are
	// its events then.
	Channel string `json:"channel,omitempty"`
	Change  string `json:"change,omitempty"`
}

// EventNetwork is where somebody signed in from, as far as it is known.
type EventNetwork struct {
	Country  string `json:"country,omitempty"`
	Province string `json:"province,omitempty"`
	Provider string `json:"provider,omitempty"`
	// Address is only for a channel with the addresses on.
	Address string `json:"address,omitempty"`
}

// AccountName is a user name in a message: of a mail address only the start.
func AccountName(name string) string {
	at := strings.LastIndex(name, "@")
	if at < 0 {
		return name
	}
	start := []rune(name[:at])
	return string(start[:min(2, len(start)/2)]) + "***" + name[at:]
}

// noteAccountEvent tells the channels of e, which a, just stored, is about.
func noteAccountEvent(ctx context.Context, tx *sql.Tx, a *Activity, e AccountEvent) error {
	return noteEvent(ctx, tx, "", e.Event, a.At, func() (EventData, error) {
		account := e.Account
		account.ActivityID, account.User = a.ID, AccountName(account.User)
		account.Users = slices.Clone(account.Users)
		for i, name := range account.Users {
			account.Users[i] = AccountName(name)
		}
		tell, err := true, error(nil)
		switch e.Event {
		case EventNewNetwork:
			tell, err = newNetwork(ctx, tx, a, e)
			account.Days = e.KnownFor
		case EventFailedSignIns:
			tell, err = manyFailures(ctx, tx, a, &account, e.Administrator)
		}
		if err == nil && !tell {
			err = errNotTold
		}
		if err != nil {
			return EventData{}, err
		}
		actor, err := accountActor(ctx, tx, a, e.By)
		return EventData{Actor: actor, Account: &account}, err
	})
}

// accountActor is who did it. Its name is always told.
func accountActor(ctx context.Context, tx *sql.Tx, a *Activity, by string) (EventActor, error) {
	if by == "" {
		if a.ActorType != ActorTypeUser && a.ActorType != ActorTypeAPIToken {
			return EventActor{Type: a.ActorType, ID: a.ActorUser}, nil
		}
		by = a.ActorUser
	}
	actor := EventActor{Type: "user", ID: by}
	err := tx.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, by).Scan(&actor.Name)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	actor.Name = AccountName(actor.Name)
	return actor, err
}

// signIns is the condition on a row of a sign-in of its actor, or of the making
// of their account by themselves.
const signIns = `actor_user = ? AND outcome = 'success' AND
	(action IN ('user.login', 'user.terminal_sign_in', 'user.bootstrap') OR action = 'user.create' AND target_id = actor_user)`

// newNetwork reports whether a is a sign-in from a network that its user has not
// used for e.KnownFor days.
func newNetwork(ctx context.Context, tx *sql.Tx, a *Activity, e AccountEvent) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT actor_ip FROM activities WHERE `+signIns+` AND at >= ? AND id <> ? AND actor_ip IS NOT NULL
		GROUP BY actor_ip ORDER BY MAX(at) DESC LIMIT ?`, a.ActorUser, a.At.UTC().AddDate(0, 0, -e.KnownFor), a.ID, maxNetworks)
	if err != nil {
		return false, err
	}
	addresses, err := scanStrings(rows)
	if err != nil {
		return false, err
	}
	if len(addresses) == 0 {
		return !e.First, nil
	}
	is := e.Network(a.ActorIP)
	return !slices.ContainsFunc(addresses, func(address string) bool { return e.Network(address) == is }), nil
}

// manyFailures counts the failed sign-ins of the user since the last one that
// worked, a being the last of them, and reports whether to tell of them.
func manyFailures(ctx context.Context, tx *sql.Tx, a *Activity, account *EventAccount, administrator bool) (bool, error) {
	if account.NoCode { // counted already: each is a usual first step, with no row
		return toldToday(ctx, tx, a, account, administrator)
	}
	since := a.At.UTC().Add(-failuresFor)
	var worked sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(id) FROM activities WHERE actor_user = ? AND action = 'user.login' AND outcome = 'success' AND at >= ?`,
		a.TargetID, since).Scan(&worked); err != nil {
		return false, err
	}
	reason, enough := `bad_password`, WrongPasswords
	if account.RightPassword {
		reason, enough = `wrong_code`, WrongCodes
	}
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM activities WHERE target_id = ? AND target_type = 'user' AND action = 'user.login_failed'
		AND at >= ? AND id > ? AND meta LIKE ?`, a.TargetID, since, worked.Int64, `%"reason":"`+reason+`"%`).Scan(&account.Failures)
	if err != nil || account.Failures < enough {
		return false, err
	}
	return toldToday(ctx, tx, a, account, administrator)
}

// failuresTold is the value of StateFailuresTold: the users, by id, that the
// channels were told of on a day.
type failuresTold struct {
	Day       string   `json:"day"`
	Passwords []string `json:"passwords"`
	Codes     []string `json:"codes"`
	// The same of administrators.
	AdminPasswords []string `json:"admin_passwords,omitempty"`
	AdminCodes     []string `json:"admin_codes,omitempty"`
}

// of is the list for such a failure, and how many it can have.
func (t *failuresTold) of(administrator, code bool) (*[]string, int) {
	switch {
	case administrator && code:
		return &t.AdminCodes, adminsToldADay
	case administrator:
		return &t.AdminPasswords, adminsToldADay
	case code:
		return &t.Codes, toldADay
	}
	return &t.Passwords, toldADay
}

// toldToday counts one more message about the user of a, or reports false when
// there was one today, or enough of others. Wrong codes count apart, so that
// guessing at many names cannot hide them.
func toldToday(ctx context.Context, tx *sql.Tx, a *Activity, account *EventAccount, administrator bool) (bool, error) {
	var told failuresTold
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM server_state WHERE key = ?`, StateFailuresTold).Scan(&raw)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &told)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("server_state %s: %w", StateFailuresTold, err)
	}
	if today := a.At.UTC().Format(time.DateOnly); told.Day < today {
		told = failuresTold{Day: today}
	}
	users, most := told.of(administrator, account.RightPassword)
	if len(*users) >= most || slices.Contains(*users, a.TargetID) {
		return false, nil
	}
	*users = append(*users, a.TargetID)
	account.LastToday = len(*users) == most
	return true, setState(ctx, tx, StateFailuresTold, told)
}

// AccountEventsUnasked reports whether an administrator is still to be asked if
// the channels of the server are told of AccountEvents: there are some, none is,
// and nobody has answered.
func (r *AlertsRepo) AccountEventsUnasked(ctx context.Context) (bool, error) {
	var answered int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM server_state WHERE key = ?`, StateAccountEventsAnswered).Scan(&answered); err != nil || answered > 0 {
		return false, err
	}
	channels, err := serverChannelEvents(ctx, r.db, "")
	for _, events := range channels {
		if slices.ContainsFunc(events, isAccountEvent) {
			return false, err
		}
	}
	return len(channels) > 0, err
}

// AccountEventsTold reports whether a channel of the server that is on is told of
// one of AccountEvents.
func (r *AlertsRepo) AccountEventsTold(ctx context.Context) (bool, error) {
	channels, err := serverChannelEvents(ctx, r.db, ` AND enabled = 1`)
	for _, events := range channels {
		if slices.ContainsFunc(events, isAccountEvent) {
			return true, err
		}
	}
	return false, err
}

// AnswerAccountEvents stores the answer, and with on has every channel of the
// server told of all of them. It returns how many that changed.
func (r *AlertsRepo) AnswerAccountEvents(ctx context.Context, on bool, by string, now time.Time) (changed int, err error) {
	err = r.inTx(ctx, "answer account events", func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		if err := setState(ctx, tx, StateAccountEventsAnswered, true); err != nil || !on {
			return err
		}
		channels, err := serverChannelEvents(ctx, tx, "")
		if err != nil {
			return err
		}
		for id, events := range channels {
			all := slices.Compact(slices.Sorted(slices.Values(slices.Concat(events, AccountEvents))))
			if len(all) == len(events) {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE alert_channels SET events = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
				strings.Join(all, ","), by, now.UnixMilli(), id); err != nil {
				return err
			}
			changed++
		}
		return nil
	})
	return changed, err
}

// OnlyAccountEvents returns those of events that are AccountEvents.
func OnlyAccountEvents(events []string) []string {
	return slices.DeleteFunc(slices.Clone(events), func(event string) bool { return !isAccountEvent(event) })
}

func isAccountEvent(event string) bool { return slices.Contains(AccountEvents, event) }

// noteAccountEventsChosen counts as the answer that w has such events: who turns
// them off again is not asked.
func noteAccountEventsChosen(ctx context.Context, db execer, w *AlertChannel) error {
	if w.ProjectID != "" || !slices.ContainsFunc(w.Events, isAccountEvent) {
		return nil
	}
	return setState(ctx, db, StateAccountEventsAnswered, true)
}

// serverChannelEvents are the events of each channel of the server that also
// meets and, by its id.
func serverChannelEvents(ctx context.Context, db interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, and string) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, events FROM alert_channels WHERE project_id IS NULL`+and)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var id, events string
		if err := rows.Scan(&id, &events); err != nil {
			return nil, err
		}
		out[id] = splitNames(events)
	}
	return out, rows.Err()
}
