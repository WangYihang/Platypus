package hostservices

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// collected are the items of an answer in testdata.
func collected(t *testing.T, name string) []*storage.AuditItem {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	var out []*storage.AuditItem
	for _, raw := range page.Items {
		it, err := Item(raw)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, it)
	}
	return out
}

func TestFailedServices(t *testing.T) {
	for name, want := range map[string][]string{
		"systemd": {
			"backup-db.service: exit code 1",
			"fast-loop.service: exit code 3, after 5 automatic restarts",
			"oom.service: out of memory",
			"pre.service: a command before or after the main program failed",
			"signal.service: ended by signal 11 (SEGV)",
			"timeout.service: it did not start or stop in time",
		},
		// A stopped service is no problem.
		"openrc": {"crash: it ended by itself"},
	} {
		items := collected(t, name)
		var got []string
		for _, p := range Problems(items, nil) {
			if p.Problem != failed || p.Severity != storage.SeverityHigh {
				t.Errorf("%s: %+v", name, p)
			}
			got = append(got, p.Detail)
			if chinese, known := translate.Chinese.Detail(p.Detail); !known {
				t.Errorf("internal/translate/details.go lacks a form of %q: %q", p.Detail, chinese)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%s", name, strings.Join(got, "\n"))
		}
		flagged := 0
		for _, it := range items {
			flagged += len(it.Flags)
		}
		if found := Evaluate(items); flagged != len(want) || len(found) != 1 {
			t.Errorf("%s: %d flagged, findings %+v", name, flagged, found)
		}
	}
}

func TestReason(t *testing.T) {
	number := func(n int) *int { return &n }
	for want, s := range map[string]State{
		"exit code 203, the program could not be started": {Result: "exit-code", ExitCode: number(203)},
		"crashed with signal 6 (ABRT)":                    {Result: "core-dump", Signal: number(6)},
		"ended by signal 40":                              {Result: "signal", Signal: number(40)},
		"it was started too often in a short time":        {Result: "start-limit-hit", ExitCode: number(1)},
		"exec-condition":                                  {Result: "exec-condition"},
		"no reason known":                                 {},
	} {
		if got := s.reason(); got != want {
			t.Errorf("%+v: %q, want %q", s, got, want)
		}
	}
}

func TestReasonsInChinese(t *testing.T) {
	reasons := append(slices.Collect(maps.Values(results)), slices.Collect(maps.Values(exitCodes))...)
	reasons = append(reasons, "x.service: exec-condition, after 2 automatic restarts", "x.service: automatic restarts in the last 15 minutes: 4")
	for _, reason := range reasons {
		if chinese, known := translate.Chinese.Detail(reason); !known {
			t.Errorf("internal/translate/details.go lacks a form of %q: %q", reason, chinese)
		}
	}
}

// host is one service, collected again and again and stored between.
type host struct {
	t      *testing.T
	stored []*storage.AuditItem
	at     int64
}

func (h *host) collect(after int64, s State) *Service {
	h.t.Helper()
	raw, _ := json.Marshal(s)
	it, err := Item(raw)
	if err != nil {
		h.t.Fatal(err)
	}
	now := h.at + after
	if err := Compare([]*storage.AuditItem{it}, h.stored, h.at, now); err != nil {
		h.t.Fatal(err)
	}
	details, _ := json.Marshal(it.Item)
	h.stored, h.at = []*storage.AuditItem{{Name: it.Name, Item: json.RawMessage(details)}}, now
	return it.Item.(*Service)
}

func TestLooping(t *testing.T) {
	const minute = 60
	type step struct {
		after, restarts int64
		looping         bool
	}
	for name, steps := range map[string][]step{
		"three within 15 minutes, until 15 without one": {
			{0, 7, false}, {5 * minute, 8, false}, {5 * minute, 9, false}, {4 * minute, 10, true},
			{5 * minute, 10, true}, {5 * minute, 10, true}, {5 * minute, 10, false},
		},
		"slower than that":                    {{0, 0, false}, {10 * minute, 1, false}, {10 * minute, 2, false}, {10 * minute, 3, false}},
		"all in one interval":                 {{0, 0, false}, {5 * minute, 40, true}},
		"the first collection knows no pace":  {{0, 500, false}, {5 * minute, 500, false}},
		"started by hand":                     {{0, 9, false}, {5 * minute, 12, true}, {5 * minute, 0, false}, {5 * minute, 1, false}},
		"started by hand and loops again":     {{0, 9, false}, {5 * minute, 12, true}, {5 * minute, 4, true}},
		"many over a day are few in 15 min":   {{0, 0, false}, {24 * 60 * minute, 100, false}},
		"a collection late, at the same pace": {{0, 0, false}, {5 * minute, 5, true}, {60 * minute, 65, true}},
	} {
		t.Run(name, func(t *testing.T) {
			h := &host{t: t, at: 1_000_000}
			for i, st := range steps {
				s := h.collect(st.after, State{Name: "a.service", Active: "active", Restarts: &st.restarts})
				if got := s.LoopingSinceUnix != 0; got != st.looping || got != (len(s.Flags) == 1 && s.Flags[0].Flag == looping) {
					t.Fatalf("step %d: %+v", i, s)
				}
			}
		})
	}
}

// systemctl stop ends a loop at once, and it is not counted when it starts again.
func TestStoppedAfterALoop(t *testing.T) {
	h := &host{t: t, at: 1_000_000}
	for i, st := range []struct {
		active   string
		restarts int64
		looping  bool
	}{{"active", 0, false}, {"activating", 9, true}, {"inactive", 12, false}, {"active", 0, false}} {
		s := h.collect(5*60, State{Name: "a.service", Active: st.active, Restarts: &st.restarts})
		if (s.LoopingSinceUnix != 0) != st.looping || (len(s.Flags) == 1) != st.looping {
			t.Errorf("step %d: %+v", i, s)
		}
	}
}

// One that systemd gave up on has failed; it does not also loop.
func TestFailedAfterALoop(t *testing.T) {
	h := &host{t: t, at: 1_000_000}
	for i, active := range []string{"active", "failed"} {
		restarts := int64(5 * i)
		s := h.collect(60, State{Name: "a.service", Active: active, Result: "start-limit-hit", Restarts: &restarts})
		if i == 1 && (len(s.Flags) != 1 || s.Flags[0].Flag != failed) {
			t.Errorf("flags = %+v", s.Flags)
		}
	}
}

func TestLastGoodRunIsKept(t *testing.T) {
	h, good, bad := &host{t: t, at: 1_000_000}, 0, 1
	job := State{Name: "backup.service", Active: "inactive", Result: "success"}
	for i, st := range []struct {
		code *int
		at   int64
		want int64
	}{{nil, 0, 0}, {&good, 500, 500}, {nil, 0, 500}, {&bad, 700, 500}, {&good, 900, 900}} {
		job.ExitCode, job.ExitedAtUnix = st.code, st.at
		if s := h.collect(300, job); s.LastGoodUnix != st.want {
			t.Errorf("collection %d: %d, want %d", i, s.LastGoodUnix, st.want)
		}
	}
}
