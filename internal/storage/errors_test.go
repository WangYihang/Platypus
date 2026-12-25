package storage

import (
	"context"
	"database/sql/driver"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestIsRefused(t *testing.T) {
	db := openTestDB(t, ":memory:")
	_, missing := db.Exec(`INSERT INTO no_such_table VALUES (1)`)
	_, null := db.Exec(`INSERT INTO activities (at) VALUES (NULL)`)
	var n int
	noNumber := db.QueryRow(`SELECT 'x'`).Scan(&n)
	closed := openTestDB(t, ":memory:")
	_ = closed.Close()
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"no such table":   {missing, true},
		"a column NULL":   {null, true},
		"not a number":    {noNumber, true},
		"no action":       {db.Activities().Record(t.Context(), &Activity{Category: CategoryAgent}), true},
		"closed":          {closed.PingContext(t.Context()), true},
		"too long":        {&pgconn.PgError{Code: "22001"}, true},
		"shutting down":   {&pgconn.PgError{Code: "57P01"}, false},
		"no connections":  {&pgconn.PgError{Code: "53300"}, false},
		"read only":       {&pgconn.PgError{Code: "25006"}, false},
		"out of time":     {context.DeadlineExceeded, false},
		"connection lost": {driver.ErrBadConn, false},
		"another writer":  {errWriterBusy, false},
		"none":            {nil, false},
	} {
		if got := IsRefused(tc.err); got != tc.want {
			t.Errorf("%s: %v for %v", name, got, tc.err)
		}
	}
}
