package usage

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Address is the receiver. It is not in the source: only the release build of
// this repository sets it, and without it nobody is asked and nothing is sent.
// A fork that wants statistics sets its own:
//
//	-X github.com/WangYihang/Platypus/internal/usage.Address=https://...
var Address string

// Ways to switch the statistics off for good, in Statistics.OffBy.
const (
	OffByOption     = "usage_statistics"
	OffByDoNotTrack = "do_not_track"
)

// Options are what a Service works with.
type Options struct {
	DB *storage.DB
	// Address is the receiver. Empty: the statistics are not offered, and
	// nothing is sent.
	Address string
	// OffBy is what switched them off in the configuration, "" for nothing.
	// Then nobody is asked, and nothing is sent.
	OffBy string
	Log   *slog.Logger
}

// Service asks, makes the message and sends it.
type Service struct {
	Options
	now func() time.Time
}

// New builds the service. Run sends.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{Options: o, now: time.Now}
}

// Keys of server_state. Only people write the first, and only the sender the
// other two, so that a message on its way cannot switch sharing on again.
const (
	keyAnswer = "usage_statistics_answer"
	keyWeek   = "usage_statistics_week"
	keyLast   = "usage_statistics_last"
)

// answer is what an administrator chose. Without it nobody has.
type answer struct {
	Share bool `json:"share"`
	// Format is that of the message that was shown.
	Format int `json:"format"`
	// Since is when sharing was switched on.
	Since time.Time `json:"since,omitzero"`
	// Offset is when in a week to send, from its start. It is random, so that
	// not all servers send at once.
	Offset time.Duration `json:"offset,omitempty"`
}

// sharing reports whether there is a yes to what this version sends.
func (a *answer) sharing() bool { return a.Share && a.Format == Format }

// Attempt is the last time the server tried to send.
type Attempt struct {
	At time.Time `json:"at"`
	// Arrived: the receiver confirmed it.
	Arrived bool     `json:"arrived"`
	Message *Message `json:"message"`
}

const (
	// firstAfter leaves time to change one's mind.
	firstAfter = 24 * time.Hour
	week       = 7 * 24 * time.Hour
)

// Statistics is what the web UI shows.
type Statistics struct {
	// Available: this build knows where to send to. If not, the rest is empty.
	Available bool `json:"available"`
	// Receiver is the name of the host that gets the messages.
	Receiver string `json:"receiver,omitempty"`
	// OffBy is what switched the statistics off in the configuration.
	OffBy string `json:"off_by,omitempty" enums:"usage_statistics,do_not_track"`
	// Ask: nobody has answered yet; or somebody agreed, and what is sent has
	// changed since.
	Ask bool `json:"ask"`
	// Sharing: an administrator switched it on.
	Sharing bool `json:"sharing"`
	// Next is when the next message is sent.
	Next *time.Time `json:"next,omitempty"`
	// Last is the last attempt to send one.
	Last *Attempt `json:"last,omitempty"`
	// Message is what would be sent now.
	Message *Message `json:"message,omitempty"`
	// Fields say what each field is for.
	Fields []Reason `json:"fields,omitempty"`
}

// Reason says what a field of the message is for.
type Reason struct {
	Name string `json:"name"`
	Why  Text   `json:"why"`
}

// Statistics describes the statistics of this server.
func (s *Service) Statistics(ctx context.Context) (*Statistics, error) {
	st := &Statistics{Available: s.Address != ""}
	if !st.Available {
		return st, nil
	}
	if u, err := url.Parse(s.Address); err == nil {
		st.Receiver = u.Host
	}
	for _, f := range Fields {
		st.Fields = append(st.Fields, Reason{Name: f.Name, Why: f.Why})
	}
	a, answered, err := s.answer(ctx)
	if err != nil {
		return nil, err
	}
	st.OffBy, st.Sharing = s.OffBy, a.sharing()
	st.Ask = s.OffBy == "" && (!answered || a.Share && !a.sharing())
	var last Attempt
	if sent, err := s.DB.State(ctx, keyLast, &last); err != nil {
		return nil, err
	} else if sent {
		st.Last = &last
	}
	if st.Sharing && s.OffBy == "" {
		next, err := s.next(ctx, a)
		if err != nil {
			return nil, err
		}
		if now := s.now().UTC(); next.Before(now) {
			next = now
		}
		st.Next = &next
	}
	st.Message, err = s.message(ctx)
	return st, err
}

// ErrOff is returned if sharing cannot be switched on here.
var ErrOff = errors.New("this server cannot share usage statistics: they are switched off in its configuration, or its build has no receiver")

// Share stores the answer of an administrator. changed is false if the server
// shares exactly when it did before.
func (s *Service) Share(ctx context.Context, share bool) (changed bool, err error) {
	if share && (s.OffBy != "" || s.Address == "") {
		return false, ErrOff
	}
	old, _, err := s.answer(ctx)
	if err != nil || share && old.sharing() {
		return false, err
	}
	a := answer{Share: share, Format: Format}
	if share {
		a.Since = s.now().UTC()
		// Not in the last hour, where the next week may begin on the way.
		a.Offset = rand.N(week - time.Hour) //nolint:gosec // G404: only spreads the servers, nothing secret
	}
	return share || old.Share, s.DB.SetState(ctx, keyAnswer, a)
}

// answer reads what was chosen, and whether anything was.
func (s *Service) answer(ctx context.Context) (a *answer, answered bool, err error) {
	a = &answer{}
	answered, err = s.DB.State(ctx, keyAnswer, a)
	return a, answered, err
}

// next is when to send: a day after the yes, and then once in each calendar
// week (UTC).
func (s *Service) next(ctx context.Context, a *answer) (time.Time, error) {
	first := a.Since.Add(firstAfter)
	var noted string
	if ok, err := s.DB.State(ctx, keyWeek, &noted); err != nil || !ok {
		return first, err
	}
	monday, err := time.Parse(time.DateOnly, noted)
	if err != nil {
		return first, err
	}
	if next := monday.Add(week + a.Offset); next.After(first) {
		return next, nil
	}
	return first, nil
}

// weekOf is the Monday of the week of t, in UTC.
func weekOf(t time.Time) string {
	t = t.UTC()
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7).Format(time.DateOnly)
}
