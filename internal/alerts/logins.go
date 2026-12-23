package alerts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// loginOverlap: a collection stamps its events with the time it
	// began and takes two minutes at most (inventory.Timeout), so an
	// evaluation in between must look this far back.
	loginOverlap = 5 * time.Minute
	// loginMemory bounds how old an event may be to count, and so how
	// long the baseline remembers what it reported.
	loginMemory = 30 * 24 * time.Hour
	// topAddresses are named in an alert about failed logins.
	topAddresses = 5
)

// loginBaseline is the baseline of the login events.
type loginBaseline struct {
	// Start is the first evaluation, Until the last one, in Unix seconds.
	Start int64 `json:"start"`
	Until int64 `json:"until"`
	// Reported is the time (Unix microseconds) up to which a rule has
	// reported, by rule and address.
	Reported map[string]int64 `json:"reported,omitempty"`
}

func reportedKey(r rule, address string) string { return r.ID + " " + address }

func (e *Engine) logins(ctx context.Context, in *input, base *loginBaseline, out *storage.AlertChanges) error {
	now := in.now.Unix()
	since := base.Until - int64(loginOverlap/time.Second)
	base.Until = now
	if in.first {
		base.Start = now
		return nil
	}
	floor := max(base.Start, now-int64(loginMemory/time.Second)) * 1e6
	for key, at := range base.Reported {
		if at < floor {
			delete(base.Reported, key)
		}
	}
	after, burst := in.of(storage.AlertLoginAfterFailures), in.of(storage.AlertLoginFailures)
	var window time.Duration
	for _, r := range slices.Concat(after, burst) {
		window = max(window, r.window())
	}
	if window == 0 {
		return nil
	}
	first, last, err := e.db.AuthEvents().CollectedSpan(ctx, in.host.ID, since, floor-window.Microseconds())
	if err != nil || last == 0 {
		return err
	}
	// What is new can complete a pattern with what was there, before it
	// or after it: the logs of a host are not read in step.
	attempts, err := e.db.AuthEvents().LoginAttempts(ctx, in.host.ID, first-window.Microseconds(), last+window.Microseconds(), 0)
	if err != nil {
		return err
	}
	if base.Reported == nil {
		base.Reported = map[string]int64{}
	}
	for _, r := range after {
		out.Raise = append(out.Raise, in.loginsAfterFailures(r, attempts, floor, base.Reported)...)
	}
	for _, r := range burst {
		out.Raise = append(out.Raise, in.failedLogins(r, attempts, floor, base.Reported)...)
	}
	return nil
}

// window sums the failed attempts of the last while.
type window struct {
	length int64
	events []storage.LoginAttempt
	failed int64
}

// add moves the window on to a, and counts it when it failed.
func (w *window) add(a storage.LoginAttempt) {
	drop := 0
	for drop < len(w.events) && w.events[drop].TsUs < a.TsUs-w.length {
		w.failed -= w.events[drop].Times
		drop++
	}
	w.events = w.events[drop:]
	if !a.Success {
		w.events = append(w.events, a)
		w.failed += a.Times
	}
}

// loginsAfterFailures finds logins from an address that failed at least
// r.Failures times in the r.WindowMin minutes before, one alert per
// address.
func (in *input) loginsAfterFailures(r rule, attempts []storage.LoginAttempt, floor int64, reported map[string]int64) []storage.AlertRaise {
	type hit struct {
		login          storage.LoginAttempt
		failed, logins int64
	}
	hits, windows := map[string]*hit{}, map[string]*window{}
	from := max(floor, r.ActiveFrom*1000)
	for _, a := range attempts {
		if a.RemoteIP == "" {
			continue
		}
		w := windows[a.RemoteIP]
		if w == nil {
			w = &window{length: r.window().Microseconds()}
			windows[a.RemoteIP] = w
		}
		w.add(a)
		if !a.Success || a.TsUs < from || a.TsUs <= reported[reportedKey(r, a.RemoteIP)] || w.failed < int64(r.Failures) {
			continue
		}
		if hits[a.RemoteIP] == nil {
			hits[a.RemoteIP] = &hit{}
		}
		h := hits[a.RemoteIP]
		h.login, h.failed = a, w.failed
		h.logins++
	}
	var out []storage.AlertRaise
	for address, h := range hits {
		reported[reportedKey(r, address)] = h.login.TsUs
		title := sentence.Of("login_after_failures", "%s logged in from %s after %d failed logins", "user", h.login.User, "address", address, "count", h.failed)
		if h.login.User == "" {
			title = sentence.Of("someone_after_failures", "Someone logged in from %s after %d failed logins", "address", address, "count", h.failed)
		}
		detail := sentence.Of("logins_failed_before", "%d logins from this address failed in the %d minutes before.", "count", h.failed, "minutes", r.WindowMin).
			And(sentence.Of("login_at", "The login was at %s by the host's clock.", "time", utc(time.UnixMicro(h.login.TsUs))))
		if h.logins > 1 {
			detail = detail.And(sentence.Of("last_of_logins", "It is the last of %d such logins.", "count", h.logins))
		}
		c := in.raise(r, address, r.Severity, title, detail)
		c.Count = h.logins
		out = append(out, c)
	}
	return out
}

// failedLogins finds r.Failures failed logins within r.WindowMin minutes
// over all addresses, one alert for the host.
func (in *input) failedLogins(r rule, attempts []storage.LoginAttempt, floor int64, reported map[string]int64) []storage.AlertRaise {
	from := max(floor, r.ActiveFrom*1000, reported[reportedKey(r, "")]+1)
	w := &window{length: r.window().Microseconds()}
	var peak []storage.LoginAttempt
	var most, last int64
	for _, a := range attempts {
		if a.Success || a.TsUs < from {
			continue
		}
		w.add(a)
		last = a.TsUs
		if w.failed > most {
			// Not a copy: add only cuts the front and appends.
			most, peak = w.failed, w.events
		}
	}
	if most < int64(r.Failures) {
		return nil
	}
	reported[reportedKey(r, "")] = last
	return []storage.AlertRaise{in.raise(r, "", r.Severity,
		sentence.Of("logins_failed", "%d failed logins within %d minutes", "count", most, "minutes", r.WindowMin),
		sentence.Of("last_failed_at", "The last of them was at %s by the host's clock.", "time", utc(time.UnixMicro(peak[len(peak)-1].TsUs))).And(busiest(peak)))}
}

// busiest names the addresses most of the attempts came from.
func busiest(attempts []storage.LoginAttempt) sentence.Text {
	times := map[string]int64{}
	for _, a := range attempts {
		if a.RemoteIP != "" {
			times[a.RemoteIP] += a.Times
		}
	}
	if len(times) == 0 {
		return sentence.Of("no_address", "The log names no address.")
	}
	addresses := make([]string, 0, len(times))
	for ip := range times {
		addresses = append(addresses, ip)
	}
	slices.SortFunc(addresses, func(a, b string) int { return cmp.Or(cmp.Compare(times[b], times[a]), cmp.Compare(a, b)) })
	named := make([]string, 0, topAddresses)
	for _, ip := range addresses[:min(topAddresses, len(addresses))] {
		named = append(named, fmt.Sprintf("%s (%d)", ip, times[ip]))
	}
	if more := len(addresses) - len(named); more > 0 {
		return sentence.Of("busiest_and_more", "Busiest addresses: %s and %d more.", "addresses", strings.Join(named, ", "), "more", more)
	}
	return sentence.Of("busiest", "Busiest addresses: %s.", "addresses", strings.Join(named, ", "))
}
