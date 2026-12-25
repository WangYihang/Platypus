package storage_test

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A reader without FullCommands neither gets a complete command nor finds the
// row by it. The longest command is found by its last word.
func TestActivities_FullCommand(t *testing.T) {
	db := newTestDB(t)
	full := "run " + strings.Repeat("<ab> ", 13_100) + "hunter2"
	for _, a := range []*storage.Activity{
		{Action: "command.exec", Meta: `{"command":"run <ab…"}`, FullCommand: full},
		{Action: "command.exec", Meta: `{"command":"run hostname"}`},
	} {
		a.Category = storage.CategoryCommand
		if err := db.Activities().Record(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		q              string
		sees           bool
		found          int
		command, hides bool
	}{
		{"run", false, 2, false, true},
		{"run", true, 2, true, false},
		{"hunter2", false, 0, false, false},
		{"hunt", false, 0, false, false},
		{"hunter2", true, 1, true, false},
		{"command.exec hunter2", true, 1, true, false},
		{"hostname hunter2", true, 0, false, false},
	} {
		f := storage.ActivityFilter{Search: tc.q, FullCommands: tc.sees}
		rows, _, err := db.Activities().List(t.Context(), storage.AllHosts(), f)
		if err != nil {
			t.Fatal(err)
		}
		n, _, err := db.Activities().Count(t.Context(), storage.AllHosts(), f)
		if err != nil || len(rows) != tc.found || int(n) != tc.found {
			t.Errorf("%q, sees %t: %d rows, count %d, %v, want %d", tc.q, tc.sees, len(rows), n, err, tc.found)
		}
		command, hides := false, false
		for _, r := range rows {
			command, hides = command || r.FullCommand == full, hides || r.FullCommandHidden
		}
		if command != tc.command || hides != tc.hides {
			t.Errorf("%q, sees %t: command %t, hidden %t", tc.q, tc.sees, command, hides)
		}
	}
	if _, err := db.ExecContext(t.Context(), `DELETE FROM activities`); err != nil {
		t.Fatal(err)
	}
}
