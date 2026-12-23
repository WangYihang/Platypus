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
	// ID is the random number. It stays when sharing is switched off, until
	// what was sent under it is deleted.
	ID string `json:"id,omitempty"`
	// Since is when sharing was switched on.
	Since time.Time `json:"since,omitzero"`
}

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
	// Ask: nobody has answered yet, and there is a host.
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
	st.Sharing, st.ID = a.Share, a.ID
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
	if a.Share && !s.Off {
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

// ErrOff is returned if sharing cannot be switched on here.
var ErrOff = errors.New("usage statistics are switched off in the configuration of this server")

// Share stores the answer of an administrator.
func (s *Service) Share(ctx context.Context, share bool) error {
	if share && (s.Off || s.Address == "") {
		return ErrOff
	}
	a, answered, err := s.answer(ctx)
	if err != nil || answered && a.Share == share {
		return err
	}
	a.Share = share
	if share {
		a.Since = s.now().UTC()
		if a.ID == "" {
			a.ID = newID()
		}
	} else if a.ID != "" {
		last, err := s.attempt(ctx, a.ID)
		if err != nil {
			return err
		}
		if last == nil {
			// Nothing was sent under it.
			a.ID = ""
		}
	}
	return s.save(ctx, keyAnswer, a)
}

// Delete has the receiver delete what was sent. A server that still shares
// starts again with a new number. If the receiver does not confirm, nothing
// changes here, so that one can try again.
func (s *Service) Delete(ctx context.Context) error {
	a, _, err := s.answer(ctx)
	if err != nil || a.ID == "" {
		return err
	}
	if err := s.remove(ctx, a.ID); err != nil {
		return &ReceiverError{err}
	}
	// Somebody may have answered meanwhile.
	if a, _, err = s.answer(ctx); err != nil {
		return err
	}
	a.ID = ""
	if a.Share {
		a.ID, a.Since = newID(), s.now().UTC()
	}
	if err := s.save(ctx, keyAnswer, a); err != nil {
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
	answered, err = s.load(ctx, keyAnswer, &a)
	return a, answered, err
}

// attempt reads the last attempt under this number, nil if there was none.
func (s *Service) attempt(ctx context.Context, id string) (*attempt, error) {
	var last attempt
	found, err := s.load(ctx, keyAttempt, &last)
	if err != nil || !found || last.Document == nil || last.Document.ID != id {
		return nil, err
	}
	return &last, nil
}

func (s *Service) load(ctx context.Context, key string, into any) (bool, error) {
	row, err := s.DB.AdminSettings().Get(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(row.Value), into)
}

// save stores a row. The activity log has who changed the answer.
func (s *Service) save(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.DB.AdminSettings().Upsert(ctx, key, string(raw), storage.SystemUserID, s.now().UTC())
}
