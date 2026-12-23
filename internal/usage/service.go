package usage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Options are what a Service works with.
type Options struct {
	DB *storage.DB
	// Address is the website; the receiver is on a path below it. Empty: the
	// statistics are not offered, and nothing is sent.
	Address string
	// Off is the choice of the configuration: nobody is asked, and nothing
	// is sent.
	Off bool
	// Mesh reports whether the mesh is on.
	Mesh func() bool
	Log  *slog.Logger
}

// Service asks, makes the document and sends it.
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

// The two rows in admin_settings. Only the administrators' answers write the
// first, so that a document on its way cannot switch sharing on again.
const (
	keyAnswer  = "usage_statistics.answer"
	keyAttempt = "usage_statistics.attempt"
)

// answer is what an administrator chose. Without the row nobody has.
type answer struct {
	Share bool `json:"share"`
	// Format is that of the document that was shown.
	Format int `json:"format"`
	// ID is the random number. It stays when sharing is switched off, until
	// what was sent under it is deleted.
	ID string `json:"id,omitempty"`
	// Since is when sharing was switched on.
	Since time.Time `json:"since,omitzero"`
}

// sharing reports whether there is a yes to what this version sends.
func (a *answer) sharing() bool { return a.Share && a.Format == Format }

// Attempt is the last time the server tried to send.
type Attempt struct {
	At time.Time `json:"at"`
	OK bool      `json:"ok"`
	// Error says why it failed.
	Error    string          `json:"error,omitempty"`
	Document *WeeklyDocument `json:"document"`
}

// attempt is an Attempt as it is stored: with the time of the next one.
type attempt struct {
	Attempt
	Next time.Time `json:"next"`
	// Then is there if Next is only a second try: when the one after it is.
	Then time.Time `json:"then,omitzero"`
}

const (
	// firstAfter leaves time to change one's mind.
	firstAfter = 24 * time.Hour
	every      = 7 * 24 * time.Hour
)

// Statistics is what the settings page shows.
type Statistics struct {
	// Available: this build knows where to send to. If not, the rest is empty.
	Available bool `json:"available"`
	// Off: the configuration of the server switched the statistics off.
	Off bool `json:"off"`
	// Ask: nobody has answered yet, and there is a host; or somebody agreed, and
	// what is sent has changed since. Then there is an id.
	Ask bool `json:"ask"`
	// Sharing: an administrator switched it on.
	Sharing bool `json:"sharing"`
	// ID is the random number. It is there without sharing if what was sent
	// under it was not deleted.
	ID string `json:"id,omitempty"`
	// Next is when the next document is sent.
	Next *time.Time `json:"next,omitempty"`
	// Last is the last attempt to send one.
	Last *Attempt `json:"last,omitempty"`
	// Document is what would be sent now. Its id is empty while there is none.
	Document *WeeklyDocument `json:"document,omitempty"`
	// Fields explain it.
	Fields []DocumentField `json:"fields,omitempty"`
	// KeepDays is how long the receiver keeps a document.
	KeepDays int `json:"keep_days"`
}

// DocumentField explains one field of the document.
type DocumentField struct {
	Name string    `json:"name"`
	What Bilingual `json:"what"`
	Why  Bilingual `json:"why"`
}

// Statistics describes the statistics of this server.
func (s *Service) Statistics(ctx context.Context) (*Statistics, error) {
	st := &Statistics{Available: s.Address != "", Off: s.Off, KeepDays: KeepDays}
	if !st.Available {
		return st, nil
	}
	for _, f := range Fields {
		st.Fields = append(st.Fields, DocumentField{Name: f.Name, What: f.What, Why: f.Why})
	}
	a, answered, err := s.answer(ctx)
	if err != nil {
		return nil, err
	}
	st.Sharing, st.ID = a.sharing(), a.ID
	st.Ask = a.Share && !a.sharing() && !s.Off
	if !answered && !s.Off {
		if st.Ask, err = s.DB.HasHost(ctx); err != nil {
			return nil, err
		}
	}
	last, err := s.attempt(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if last != nil {
		st.Last = &last.Attempt
	}
	if a.sharing() && !s.Off {
		next := a.next(last)
		st.Next = &next
	}
	st.Document, err = s.document(ctx, a.ID)
	return st, err
}

// next is when to send.
func (a *answer) next(last *attempt) time.Time {
	first := a.Since.Add(firstAfter)
	if last != nil && last.Next.After(first) {
		return last.Next
	}
	return first
}

// after is when to send after the one of now, which last asked for, and whether
// that one is a second try.
func (a *answer) after(last *attempt, now time.Time) (next time.Time, second bool) {
	next = a.next(last).Add(every)
	if second = last != nil && !last.Then.IsZero(); second {
		next = last.Then
	}
	if !next.After(now) {
		next = now.Add(every)
	}
	return next, second
}

// ErrOff is returned if sharing cannot be switched on here.
var ErrOff = errors.New("usage statistics are switched off in the configuration of this server")

// Share stores the answer of an administrator.
func (s *Service) Share(ctx context.Context, share bool) error {
	if share && (s.Off || s.Address == "") {
		return ErrOff
	}
	return s.change(ctx, func(a *answer, answered bool) (bool, error) {
		if answered && a.Share == share && (!share || a.sharing()) {
			return false, nil
		}
		a.Share, a.Format = share, Format
		if share {
			a.Since = s.now().UTC()
			if a.ID == "" {
				a.ID = newID()
			}
			return true, nil
		}
		last, err := s.attempt(ctx, a.ID)
		if last == nil {
			// Nothing was sent under it.
			a.ID = ""
		}
		return true, err
	})
}

// change stores the answer as apply leaves it, unless apply returns false. If
// somebody else answered meanwhile, apply runs again on their answer.
func (s *Service) change(ctx context.Context, apply func(a *answer, answered bool) (bool, error)) error {
	for range 5 {
		var a answer
		old, err := s.load(ctx, keyAnswer, &a)
		if err != nil {
			return err
		}
		if write, err := apply(&a, old != ""); err != nil || !write {
			return err
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		done, err := s.DB.AdminSettings().Swap(ctx, keyAnswer, old, string(raw), storage.SystemUserID, s.now().UTC())
		if err != nil || done {
			return err
		}
	}
	return errors.New("several people answered at the same time")
}

// Delete has the receiver delete what was sent. A server that still shares
// starts again with a new number. If the receiver does not confirm, nothing
// changes here, so that one can try again.
func (s *Service) Delete(ctx context.Context) error {
	a, _, err := s.answer(ctx)
	if err != nil || a.ID == "" {
		return err
	}
	deleted := a.ID
	if err := s.remove(ctx, deleted); err != nil {
		return &ReceiverError{err}
	}
	err = s.change(ctx, func(a *answer, _ bool) (bool, error) {
		if a.ID != deleted {
			return false, nil
		}
		a.ID = ""
		if a.sharing() {
			a.ID, a.Since = newID(), s.now().UTC()
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	return s.DB.AdminSettings().Delete(ctx, keyAttempt)
}

// newID is 128 random bits, derived from nothing on this server.
func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails, see crypto/rand
	return hex.EncodeToString(b)
}

// answer reads what was chosen, and whether anything was.
func (s *Service) answer(ctx context.Context) (a answer, answered bool, err error) {
	raw, err := s.load(ctx, keyAnswer, &a)
	return a, raw != "", err
}

// attempt reads the last attempt under this number, nil if there was none.
func (s *Service) attempt(ctx context.Context, id string) (*attempt, error) {
	var last attempt
	raw, err := s.load(ctx, keyAttempt, &last)
	if err != nil || raw == "" || last.Document == nil || last.Document.ID != id {
		return nil, err
	}
	return &last, nil
}

// load reads a row, and returns it as it is stored: "" if there is none.
func (s *Service) load(ctx context.Context, key string, into any) (string, error) {
	row, err := s.DB.AdminSettings().Get(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return row.Value, json.Unmarshal([]byte(row.Value), into)
}

// saveAttempt stores the attempt. The activity log has who changed the answer.
func (s *Service) saveAttempt(ctx context.Context, a *attempt) error {
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return s.DB.AdminSettings().Upsert(ctx, keyAttempt, string(raw), storage.SystemUserID, s.now().UTC())
}
