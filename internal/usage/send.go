package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"time"
)

// path of the receiver below the address of the website
// (website/receiver/worker.ts).
const path = "/api/usage"

// look is how often Run looks whether a document is due.
const look = 10 * time.Minute

// again is when a server that was one too many tries a second time: at any time
// of the next day, as the receiver counts by the minute and by the day.
func again() time.Duration {
	return time.Hour + rand.N(23*time.Hour) //nolint:gosec // G404: only spreads the tries, nothing secret
}

// client tries once and follows no redirect. It uses HTTPS_PROXY, and shares
// no connection with other requests of the server.
var client = &http.Client{
	Transport:     transport(),
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxResponseHeaderBytes = 16 << 10
	return t
}

// ReceiverError says that the receiver did not do what it was asked.
type ReceiverError struct{ err error }

func (e *ReceiverError) Error() string { return e.err.Error() }
func (e *ReceiverError) Unwrap() error { return e.err }

// Run sends a document a week while sharing is on. One replica runs it.
func (s *Service) Run(ctx context.Context) {
	if s.Off || s.Address == "" {
		return
	}
	t := time.NewTicker(look)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.sendIfDue(ctx); err != nil && ctx.Err() == nil {
				s.Log.Warn("usage_statistics.failed", "error", err)
			}
		}
	}
}

func (s *Service) sendIfDue(ctx context.Context) error {
	a, _, err := s.answer(ctx)
	if err != nil || !a.sharing() || s.Off || s.Address == "" {
		return err
	}
	last, err := s.attempt(ctx, a.ID)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	if now.Before(a.next(last)) {
		return nil
	}
	doc, err := s.document(ctx, a.ID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if err := Check(raw); err != nil {
		return fmt.Errorf("not sent: %w", err)
	}
	// Noted first, so that a restart meanwhile does not send a second one.
	next, second := a.after(last, now)
	try := attempt{Attempt: Attempt{At: now, Error: "the server stopped before there was an answer", Document: doc}, Next: next}
	if err := s.saveAttempt(ctx, &try); err != nil {
		return err
	}
	return s.send(ctx, raw, &try, second)
}

// send sends the document of try, and notes what came of it.
func (s *Service) send(ctx context.Context, raw []byte, try *attempt, second bool) error {
	sent := s.ask(ctx, http.MethodPost, raw)
	try.OK, try.Error = sent == nil, ""
	if sent != nil {
		try.Error = sent.Error()
	}
	if !second && errors.Is(sent, statusError(http.StatusTooManyRequests)) {
		try.Next, try.Then = try.At.Add(again()), try.Next
	}

	a, _, err := s.answer(ctx)
	if err != nil {
		return err
	}
	if id := try.Document.ID; a.ID != id {
		// Deleted while the document was on its way.
		return errors.Join(sent, s.remove(ctx, id))
	}
	return errors.Join(sent, s.saveAttempt(ctx, try))
}

// remove deletes what the receiver has under the number. It is not in the
// address, which others log next to the IP address, such as Cloudflare.
func (s *Service) remove(ctx context.Context, id string) error {
	raw, err := json.Marshal(map[string]string{"id": id})
	if err != nil {
		return err
	}
	return s.ask(ctx, http.MethodDelete, raw)
}

// ask sends one request to the receiver, which confirms with 204.
func (s *Service) ask(ctx context.Context, method string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, method, s.Address+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	// Go would send its own name.
	req.Header.Set("User-Agent", "Platypus")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if u, ok := errors.AsType[*url.Error](err); ok {
			err = u.Err
		}
		// It can quote what the receiver sent, and is stored.
		return fmt.Errorf("%.200s", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return statusError(resp.StatusCode)
	}
	return nil
}

// statusError is an answer that confirms nothing.
type statusError int

func (e statusError) Error() string {
	return fmt.Sprintf("the receiver answered %d %s", int(e), http.StatusText(int(e)))
}
