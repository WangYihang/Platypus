package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Reading something from a host because a person asked for it. It goes on when
// they leave; get_inventory_status tells of it until it ends.

// readShownAfter is how long an answer waits for the result.
const readShownAfter = 2 * time.Second

// StillReading is no failure: the host is being read and the result will be
// stored. An adapter answers with it in place of the result.
type StillReading struct {
	// Read is what is read, as get_inventory_status names it.
	Read string `json:"read" example:"services"`
	// SinceUnix may be before the request: somebody else asked for it.
	SinceUnix int64 `json:"reading_since_unix"`
	// WaitingTaskID: all places of the server are taken, and it waits for one
	// as this task.
	WaitingTaskID string `json:"waiting_task_id,omitempty"`
}

func (r *StillReading) Error() string {
	if r.WaitingTaskID != "" {
		return "the server is busy: this waits since " + time.Unix(r.SinceUnix, 0).UTC().Format(time.RFC3339) +
			" and starts by itself; get_inventory_status says when it is done"
	}
	return "the host is being read since " + time.Unix(r.SinceUnix, 0).UTC().Format(time.RFC3339) +
		"; the result will be stored, get_inventory_status says when"
}

// readNow runs do, which stores what it reads and records how it went, once at
// a time for a host and what is read. do does not touch c: it may outlive it.
func (s *Service) readNow(ctx context.Context, c *Call, host *storage.Host, read string, limit time.Duration, do func(context.Context) error) error {
	return s.readAs(ctx, c, host, read, limit, true, do)
}

// readAs is readNow that never becomes a task if task is false.
func (s *Service) readAs(ctx context.Context, c *Call, host *storage.Host, read string, limit time.Duration, task bool, do func(context.Context) error) error {
	hasWaited := ctx.Value(hasWaitedKey{}) != nil
	done, err := s.placeToRead(ctx, c, host, read, task)
	if err != nil {
		return err
	}
	now := time.Now()
	id, since, err := s.beginRead(ctx, c, host, read, hasWaited)
	if err != nil || id == "" {
		done()
	}
	switch {
	case err != nil:
		return &Error{Kind: apierror.CodeInternal, Msg: "note the reading", Err: err}
	case id == "":
		return s.stillReading(c, &StillReading{Read: read, SinceUnix: since.Unix()})
	}
	end := func(followedEnd) {}
	if task {
		end, err = s.follow(ctx, c, followed{kind: taskKindInventoryRead, title: read, hosts: []*storage.Host{host}, limit: limit})
		if err != nil {
			s.endWork(context.WithoutCancel(ctx), id)
			done()
			return &Error{Kind: apierror.CodeInternal, Msg: "store the task", Err: err}
		}
	}
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	ended := make(chan error, 1)
	go func() {
		defer cancel()
		defer done()
		err := log.Guard("reading "+read, func() error { return do(bg) })
		s.endWork(context.WithoutCancel(ctx), id)
		end(followedEnd{err: err})
		ended <- err
	}()
	wait := s.readWait
	if c.Caller.Origin.bounded() || hasWaited {
		wait = limit + workDBTimeout // no page is locked, and a model or the task wants the result
	}
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
	case <-time.After(wait):
	}
	return s.stillReading(c, &StillReading{Read: read, SinceUnix: now.Unix()})
}

func (s *Service) stillReading(c *Call, r *StillReading) error {
	if c.Caller.Origin.bounded() {
		return Errorf(apierror.CodeConflict, "%s", r.Error())
	}
	return r
}

// collect is readNow for a kind of inventory.
func (s *Service) collect(ctx context.Context, c *Call, kind string, do func(context.Context) error) error {
	return s.readNow(ctx, c, c.Host, kind, inventory.Timeout, do)
}

// ReadStatus is how a reading went that only a person starts.
type ReadStatus struct {
	Read             string `json:"read" enums:"package_files,list_packages,list_services,list_listeners" jsonschema:"package_files: the check of installed files. list_…: a list for the comparison of hosts."`
	ReadingSinceUnix int64  `json:"reading_since_unix,omitempty" jsonschema:"It is being read since then; absent when it is not."`
	WaitingTaskID    string `json:"waiting_task_id,omitempty" jsonschema:"It waits since then for a free place on the server, as this task."`
	LastAttemptUnix  int64  `json:"last_attempt_unix"`
	LastSuccessUnix  int64  `json:"last_success_unix"`
	LastError        string `json:"last_error,omitempty"`
}

func readStatuses(statuses map[string]*storage.InventoryStatus, reading map[string]readingNow) []ReadStatus {
	out := []ReadStatus{}
	for _, read := range inventory.OnDemandReads {
		st, since := statuses[read], reading[read]
		if st == nil && since.unix == 0 {
			continue
		}
		r := ReadStatus{Read: read, ReadingSinceUnix: since.unix, WaitingTaskID: since.waits}
		if st != nil {
			r.LastAttemptUnix, r.LastSuccessUnix, r.LastError = st.LastAttemptUnix, st.LastSuccessUnix, st.LastError
		}
		out = append(out, r)
	}
	return out
}
