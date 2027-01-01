package usage

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// look is how often Run looks whether a message is due.
const look = 10 * time.Minute

// client tries once and follows no redirect. It uses HTTPS_PROXY, checks
// certificates as usual, and shares no connection with other requests of the
// server.
var client = &http.Client{
	Transport:     transport(),
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxResponseHeaderBytes = 16 << 10
	t.DisableKeepAlives = true
	return t
}

// Run sends a message a week while sharing is on. Only the leader runs it.
func (s *Service) Run(ctx context.Context) {
	if s.OffBy != "" || s.Address == "" {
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
				s.Log.Warn("usage_statistics.failed", "error", err.Error())
			}
		}
	}
}

// sendIfDue returns what is wrong with this server. That the message did not
// arrive is not an error: a server without internet is well.
func (s *Service) sendIfDue(ctx context.Context) error {
	a, _, err := s.answer(ctx)
	if err != nil || !a.sharing() || s.OffBy != "" || s.Address == "" {
		return err
	}
	now := s.now().UTC()
	if next, err := s.next(ctx, a); err != nil || now.Before(next) {
		return err
	}
	m, err := s.message(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := Check(raw); err != nil {
		return fmt.Errorf("not sent: %w", err)
	}
	// Noted first: neither a restart nor another leader sends a second one.
	if mine, err := s.DB.RaiseState(ctx, keyWeek, weekOf(now)); err != nil || !mine {
		return err
	}
	last := Attempt{At: now, Message: m}
	if err := s.DB.SetState(ctx, keyLast, last); err != nil {
		return err
	}
	// Somebody may have switched it off since.
	if a, _, err = s.answer(ctx); err != nil || !a.sharing() {
		return err
	}
	if err := s.post(ctx, raw); err != nil {
		s.Log.Info("usage_statistics.not_arrived", "error", err.Error())
		return nil
	}
	last.Arrived = true
	return s.DB.SetState(ctx, keyLast, last)
}

// post sends the message. The receiver confirms with 204; nothing else of its
// answer is read, and the error says nothing that it wrote.
func (s *Service) post(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	// Go would send its own name.
	req.Header.Set("User-Agent", "Platypus")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if n, ok := errors.AsType[*net.OpError](err); ok {
			return n
		}
		if n, ok := errors.AsType[net.Error](err); ok && n.Timeout() {
			return errors.New("no answer in time")
		}
		if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
			return errors.New("the certificate is not trusted")
		}
		return errors.New("no valid answer")
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the receiver answered with status %d", resp.StatusCode)
	}
	return nil
}
