package storage

import (
	"context"
	"errors"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"modernc.org/sqlite"
	sqlite3lib "modernc.org/sqlite/lib"

	"github.com/WangYihang/Platypus/internal/log"
)

// SaveProblem is why the database takes no writes.
type SaveProblem string

// The problems of a database that still answers reads.
const (
	SaveDiskFull SaveProblem = "disk_full"
	SaveReadOnly SaveProblem = "read_only"
	SaveIOError  SaveProblem = "io_error"
)

// SaveProblemOf returns why err, of a write, says that nothing can be saved,
// "" for any other error.
func SaveProblemOf(err error) SaveProblem {
	if e, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch e.Code {
		case "53100": // disk_full
			return SaveDiskFull
		case "25006": // read_only_sql_transaction
			return SaveReadOnly
		case "58030": // io_error
			return SaveIOError
		}
		return ""
	}
	if e, ok := errors.AsType[*sqlite.Error](err); ok {
		switch e.Code() & 0xff {
		case sqlite3lib.SQLITE_FULL:
			return SaveDiskFull
		case sqlite3lib.SQLITE_READONLY:
			return SaveReadOnly
		case sqlite3lib.SQLITE_IOERR, sqlite3lib.SQLITE_CANTOPEN:
			return SaveIOError
		}
		return ""
	}
	if errors.Is(err, syscall.ENOSPC) {
		return SaveDiskFull
	}
	return ""
}

// SaidOnce reports whether err only repeats that nothing can be saved, which the
// log has once from the start of it: work that comes round does not log it
// again, least of all to a disk that is full.
func SaidOnce(err error) bool { return SaveProblemOf(err) != "" }

// Once a write failed for such a reason, a small one is tried every
// saveTryEvery. The database can save again when that works and nothing
// failed for saveCalm: near the limit small writes work and larger ones do not.
const (
	saveTryEvery = 5 * time.Second
	saveCalm     = 20 * time.Second
)

const stateSaveTry = "save_try"

// Saving is whether the database takes writes.
type Saving struct {
	// Problem is "" while it does.
	Problem SaveProblem
	Since   time.Time
}

// saving hears of the errors of the driver's writes, so that it knows of a
// problem with the first write that meets it, whatever it was for.
type saving struct {
	held holding // here, as each connection of the database has it

	tryEvery, calm time.Duration

	mu   sync.Mutex
	try  func(context.Context) error // nil until the database is open
	now  Saving
	last time.Time // the last failure
}

func (s *saving) holding() *holding {
	if s == nil {
		return nil
	}
	return &s.held
}

func newSaving() *saving { return &saving{tryEvery: saveTryEvery, calm: saveCalm} }

// Saving reports whether the database takes writes now.
func (db *DB) Saving() Saving {
	if db.saving == nil {
		return Saving{}
	}
	db.saving.mu.Lock()
	defer db.saving.mu.Unlock()
	return db.saving.now
}

func (s *saving) lastFailure() time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// noted passes err on.
func (s *saving) noted(err error) error {
	if err == nil || s == nil {
		return err
	}
	problem := SaveProblemOf(err)
	if problem == "" {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.try == nil {
		return err
	}
	s.last = time.Now()
	if s.now.Problem == "" {
		s.now = Saving{Problem: problem, Since: s.last}
		log.L.Error("database.cannot_save", "problem", string(problem), "error", err.Error(),
			"hint", "agents stay connected, but nothing new is stored; if the disk is full, make room, and never delete the database or its -wal file")
		go s.untilWorks()
	}
	return err
}

func (s *saving) untilWorks() {
	tick := time.NewTicker(s.tryEvery)
	defer tick.Stop()
	for range tick.C {
		ctx, cancel := context.WithTimeout(context.Background(), s.tryEvery)
		err := s.try(ctx) // a failure comes to noted as well
		cancel()
		if err != nil && err.Error() == "sql: database is closed" {
			return
		}
		if err == nil && s.over() {
			return
		}
	}
}

func (s *saving) over() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.last) < s.calm {
		return false
	}
	log.L.Info("database.saves_again", "problem", string(s.now.Problem), "after", time.Since(s.now.Since).Round(time.Second).String())
	s.now = Saving{}
	return true
}

// TrySave writes something small.
func (db *DB) TrySave(ctx context.Context) error {
	return db.SetState(ctx, stateSaveTry, time.Now().Unix())
}

// opened starts to watch db.
func (s *saving) opened(db *DB) *DB {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.try = db.TrySave
	return db
}
