package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// path of the receiver below the address of the website
// (website/receiver/worker.mjs).
const path = "/api/usage"

// look is how often Run looks whether a document is due.
const look = 10 * time.Minute

// client tries once and follows no redirect. It uses HTTPS_PROXY.
var client = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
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
	if err != nil || !a.Share || s.Off || s.Address == "" {
		return err
	}
	last, err := s.attempt(ctx, a.ID)
	if err != nil {
		return err
	}
	now, next := s.now().UTC(), a.next(last)
	if now.Before(next) {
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
	if next = next.Add(every); !next.After(now) {
		next = now.Add(every)
	}
	try := attempt{Attempt: Attempt{At: now, Error: "the server stopped before there was an answer", Document: doc}, Next: next}
	if err := s.save(ctx, keyAttempt, &try); err != nil {
		return err
	}
	sent := s.ask(ctx, http.MethodPost, path, raw)
	try.OK, try.Error = sent == nil, ""
	if sent != nil {
		try.Error = sent.Error()
	}

	if a, _, err = s.answer(ctx); err != nil {
		return err
	}
	if a.ID != doc.ID {
		// Deleted while the document was on its way.
		return errors.Join(sent, s.remove(ctx, doc.ID))
	}
	return errors.Join(sent, s.save(ctx, keyAttempt, &try))
}

// remove deletes what the receiver has under the number.
func (s *Service) remove(ctx context.Context, id string) error {
	return s.ask(ctx, http.MethodDelete, path+"/"+id, nil)
}

// ask sends one request to the receiver, which confirms with 204.
func (s *Service) ask(ctx context.Context, method, path string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, method, s.Address+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	// Go would send its own name.
	req.Header.Set("User-Agent", "Platypus")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		// Without the address, which may end in the number.
		if u, ok := errors.AsType[*url.Error](err); ok {
			err = u.Err
		}
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the receiver answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return nil
}
