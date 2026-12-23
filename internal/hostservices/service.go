package hostservices

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	typeService = "service"
	typeTimer   = "timer"
)

// Types of units, for filters.
var Types = []string{typeService, typeTimer}

// A service loops when it restarted by itself loopRestarts times within
// loopWindow seconds, until it did not for as long.
const (
	loopWindow   = 15 * 60
	loopRestarts = 3
)

// Service is a service or timer of a host, with what follows from the
// collections before.
type Service struct {
	Type string `json:"type" enums:"service,timer" jsonschema:"service or timer."`
	State
	// LastGoodUnix is the last LastGoodRun, also when systemd has forgotten it.
	LastGoodUnix int64 `json:"last_good_unix,omitempty" jsonschema:"When the last run ended that ended with exit code 0. Kept when the host restarts, as long as the unit is loaded."`
	// Recent are the automatic restarts within loopWindow.
	Recent           []Restarts          `json:"recent_restarts,omitempty" jsonschema:"Automatic restarts seen in the last 15 minutes, by collection."`
	LoopingSinceUnix int64               `json:"looping_since_unix,omitempty" jsonschema:"Since when it keeps restarting: 3 or more automatic restarts within 15 minutes."`
	Flags            []storage.AuditFlag `json:"flags,omitempty" jsonschema:"Rules that apply, with their severity: service_failed or service_looping."`
}

// Restarts is how many there were between a collection and the one before.
type Restarts struct {
	SeenAtUnix int64 `json:"seen_at_unix"`
	Count      int64 `json:"count"`
}

// Texts are the texts from the host.
func (s *Service) Texts() []*string { return []*string{&s.Name, &s.Triggers} }

// Item reads a service or timer as the collector returns it.
func Item(raw json.RawMessage) (*storage.AuditItem, error) {
	s := &Service{Type: typeService}
	if err := json.Unmarshal(raw, &s.State); err != nil {
		return nil, err
	}
	if strings.HasSuffix(s.Name, ".timer") {
		s.Type = typeTimer
	}
	s.LastGoodUnix = s.LastGoodRun()
	s.Flags = s.flags()
	return &storage.AuditItem{Type: s.Type, Name: s.Name, Flags: s.Flags, Item: s}, nil
}

// Compare adds to items what follows from stored, those of the collection at
// storedAt: which services loop, and the last good runs that systemd forgot.
func Compare(items, stored []*storage.AuditItem, storedAt, now int64) error {
	before := make(map[string]*Service, len(stored))
	for _, it := range stored {
		s := &Service{}
		if err := json.Unmarshal(it.Item.(json.RawMessage), s); err != nil {
			return fmt.Errorf("stored service: %w", err)
		}
		before[s.Name] = s
	}
	for _, it := range items {
		s := it.Item.(*Service)
		if old := before[s.Name]; old != nil {
			s.follow(old, storedAt, now)
			s.Flags = s.flags()
			it.Flags = s.Flags
		}
	}
	return nil
}

func (s *Service) follow(old *Service, storedAt, now int64) {
	s.LastGoodUnix = cmp.Or(s.LastGoodUnix, old.LastGoodUnix)
	// One that restarts is "activating" in between: somebody stopped an inactive one.
	if s.Restarts == nil || old.Restarts == nil || s.Active == "inactive" {
		return
	}
	grew := *s.Restarts - *old.Restarts
	if grew < 0 {
		// Somebody started it, or the host: the counter began again.
		grew = *s.Restarts
	} else {
		s.LoopingSinceUnix = old.LoopingSinceUnix
		s.Recent = slices.DeleteFunc(slices.Clone(old.Recent), func(r Restarts) bool { return r.SeenAtUnix <= now-loopWindow })
	}
	// Of a longer time only the average is known.
	if gap := now - storedAt; gap > loopWindow {
		grew = grew * loopWindow / gap
	}
	if grew > 0 {
		s.Recent = append(s.Recent, Restarts{SeenAtUnix: now, Count: grew})
	}
	switch n := s.recentRestarts(); {
	case n >= loopRestarts:
		s.LoopingSinceUnix = cmp.Or(s.LoopingSinceUnix, now)
	case n == 0:
		s.LoopingSinceUnix = 0
	}
}

func (s *Service) recentRestarts() (n int64) {
	for _, r := range s.Recent {
		n += r.Count
	}
	return n
}

// judge says what is wrong with it.
func (s *Service) judge(h hostaudit.Hits) {
	switch {
	case s.Active == "failed" || s.Active == "crashed":
		reason := s.reason()
		if s.Restarts != nil && *s.Restarts > 0 {
			reason += fmt.Sprintf(", after %d automatic restarts", *s.Restarts)
		}
		h.Add(failed, storage.SeverityHigh, hostaudit.ConfidenceHigh, "%s: %s", s.Name, reason)
	case s.LoopingSinceUnix != 0:
		h.Add(looping, storage.SeverityMedium, hostaudit.ConfidenceHigh, "%s: automatic restarts in the last 15 minutes: %d", s.Name, s.recentRestarts())
	}
}

func (s *Service) flags() []storage.AuditFlag {
	h := hostaudit.Hits{}
	s.judge(h)
	var out []storage.AuditFlag
	for _, r := range ruleset.Rules {
		for _, hit := range h[r.ID] {
			out = append(out, storage.AuditFlag{Flag: r.ID, Severity: hit.Severity})
		}
	}
	return out
}
