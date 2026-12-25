package inventory

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
)

// containerRuntimes in the order in which the collector goes through them.
var containerRuntimes = [...]string{"docker", "podman", "cri"}

// runtimeTurns takes a page of each runtime in turn: the collector alone would
// begin the next one when all of the one before is there, and a slow Docker with
// much in it would take the time of the others.
type runtimeTurns struct {
	at    int
	taken bool // a cursor could be read
	next  [len(containerRuntimes)]string
	over  [len(containerRuntimes)]bool
	last  [len(containerRuntimes)]string // the last one kept, for a collection that stops
}

// after is given what a page said about the next one, and says which to ask for.
func (t *runtimeTurns) after(next string, done bool) (string, bool) {
	to := len(containerRuntimes)
	if !done {
		var c struct {
			Runtime *int `json:"runtime"`
		}
		if json.Unmarshal([]byte(next), &c) != nil || c.Runtime == nil || *c.Runtime < t.at || *c.Runtime >= to {
			return next, false // of another collector: as it says
		}
		to = *c.Runtime
	}
	t.taken = true
	for i := t.at; i < to; i++ {
		t.over[i] = true
	}
	if !done && (to == t.at || t.next[to] == "") {
		t.next[to] = next
	}
	return t.another()
}

// another is a page of the next runtime that is not over.
func (t *runtimeTurns) another() (string, bool) {
	for i := range containerRuntimes {
		if at := (t.at + 1 + i) % len(containerRuntimes); !t.over[at] {
			if t.next[at] == "" {
				t.next[at] = fmt.Sprintf(`{"runtime":%d,"phase":"Containers","after":""}`, at)
			}
			t.at = at
			return t.next[at], false
		}
	}
	return "", true
}

// kept names what comes last of each runtime that is not over.
func (t *runtimeTurns) kept() string {
	var names []string
	for i, name := range t.last {
		if name != "" && !t.over[i] {
			names = append(names, name)
		}
	}
	return strings.Join(names, " and after ")
}

// notAsked are the runtimes that the time did not reach.
func (t *runtimeTurns) notAsked(told []containers.Runtime) []containers.Runtime {
	var out []containers.Runtime
	for i, name := range containerRuntimes {
		if t.taken && !t.over[i] && !knows(told, name) {
			out = append(out, containers.Runtime{Runtime: name, Status: containers.StatusError, Message: "not asked: the collection took too long"})
		}
	}
	return out
}
