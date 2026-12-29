package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// The mails of the server's channels are counted in alert_mails, all together.
// Two shares are apart, so that nobody uses that count up to keep the messages
// about accounts and rights away: tests take their own only, and those messages
// have one beside it.
const (
	testShare    = "mails:tests"
	accountShare = "mails:accounts"
)

// What the server's channels can be. Their product is what one message of each
// takes, so the share of messages about accounts is not below it: whoever makes
// all channels but one for themselves leaves enough for that one.
const (
	MostServerChannels = 20
	MostRecipients     = 10
)

// testMailsPerHour are for the tests of all channels of the server.
const testMailsPerHour = 30

// mailShare is what an hour of the clock took of a share.
type mailShare struct {
	Hour  int64 `json:"hour"`
	Mails int   `json:"mails"`
	// Of has who took: each may once an hour.
	Of []string `json:"of,omitempty"`
}

// ReserveTestMails is ReserveMails for the test of a channel. The error has the
// limit that is reached.
func (r *AlertsRepo) ReserveTestMails(ctx context.Context, mails Mails, now time.Time) error {
	if mails.ProjectID != "" {
		return r.ReserveMails(ctx, mails, now)
	}
	mails.Limit = min(mails.Limit, testMailsPerHour)
	return r.inTx(ctx, "reserve test mails", func(tx *sql.Tx) error { return reserveShare(ctx, tx, testShare, "", mails, now) })
}

// ReserveAccountMails is ReserveMails for a message about accounts and rights.
// When the count of all is used up, each of who has one message an hour more,
// up to as many mails again as the limit, or what all channels can take.
func (r *AlertsRepo) ReserveAccountMails(ctx context.Context, who string, mails Mails, now time.Time) error {
	return r.inTx(ctx, "reserve account mails", func(tx *sql.Tx) error { return reserveAccountMails(ctx, tx, who, mails, now) })
}

func reserveAccountMails(ctx context.Context, tx *sql.Tx, who string, mails Mails, now time.Time) error {
	err := reserveMails(ctx, tx, mails, now)
	if _, full := errors.AsType[*MailLimitError](err); full {
		mails.Limit = max(mails.Limit, MostServerChannels*MostRecipients)
		more := reserveShare(ctx, tx, accountShare, who, mails, now)
		if _, full := errors.AsType[*MailLimitError](more); !full {
			return more
		}
	}
	return err // with the limit that somebody set
}

func reserveShare(ctx context.Context, tx *sql.Tx, key, who string, m Mails, now time.Time) error {
	var share mailShare
	if err := readState(ctx, tx, key, &share); err != nil {
		return err
	}
	if hour := now.Unix() / 3600; share.Hour != hour {
		share = mailShare{Hour: hour}
	}
	if share.Mails > 0 && share.Mails+m.N > m.Limit || who != "" && slices.Contains(share.Of, who) {
		return &MailLimitError{Until: time.Unix((share.Hour+1)*3600, 0), Limit: m.Limit}
	}
	share.Mails += m.N
	if who != "" {
		share.Of = append(share.Of, who)
	}
	return setState(ctx, tx, key, share)
}

// readState reads the value of key into value, which stays when there is none.
func readState(ctx context.Context, tx *sql.Tx, key string, value any) error {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM server_state WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), value)
}
