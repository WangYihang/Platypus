package operations

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A host report is made by a bulk task of one host, so nobody waits for it on
// an open connection. The report has the id of its task.

const (
	bulkKindHostReport = "host_report"

	// hostReportTimeout bounds one report and its wait for those before it.
	hostReportTimeout = 30 * time.Minute

	bulkCodeReportTooLarge = "report_too_large"
	bulkCodeReportTimeout  = "report_timeout"
	bulkCodeReportFailed   = "report_failed"
)

// reportMaker makes the reports that were asked for, a few at a time.
type reportMaker struct {
	places
	make *Op[CreateHostReportRequest, Done]
}

func (b *BulkTasks) reportKind() bulkKind {
	return bulkKind{
		action: authz.HostsRead, category: storage.CategoryAgent, stored: true, lookOnly: true,
		prepare: func(_ context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
			var req CreateHostReportRequest
			if err := json.Unmarshal([]byte(t.Request), &req); err != nil {
				return nil, errors.New("bad report request")
			}
			req.ID = t.ID
			return &bulkWork{timeout: hostReportTimeout, run: func(ctx context.Context, h *storage.Host, _ authz.HostUser, _ func(string)) bulkOutcome {
				req.HostTarget = HostTarget{Project: t.ProjectID, HostID: h.ID}
				return reportOutcome(b.hosts.makeReportFor(ctx, t, &req))
			}}, nil
		},
	}
}

// makeReportFor makes the report of t once it has a place, with the rights
// that who asked for it has then.
func (s *Service) makeReportFor(ctx context.Context, t *storage.BulkTask, req *CreateHostReportRequest) error {
	done, err := s.reporting.wait(ctx)
	if err != nil {
		return err
	}
	defer done()
	caller, err := storedCaller(ctx, s.db, t.CreatedBy, t.TokenID, OriginREST)
	if err != nil {
		return fromAuthz(err)
	}
	_, err = s.reporting.make.Do(ctx, caller, req)
	return err
}

func reportOutcome(err error) bulkOutcome {
	if err == nil {
		return bulkOutcome{state: storage.BulkSucceeded}
	}
	out := bulkOutcome{state: storage.BulkFailed, code: bulkCodeReportFailed, err: "the server could not make the report"}
	e, ok := errors.AsType[*Error](err)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		out.code, out.err = bulkCodeReportTimeout, "the report was not ready in time"
	case !ok || e.Kind == apierror.CodeInternal: // The log has the cause.
	case e.Kind == apierror.CodeInvalidArgument:
		out.code, out.err = bulkCodeReportTooLarge, e.Msg
	case e.Kind == apierror.CodeForbidden:
		return *bulkCancelled(bulkCodeForbidden, "the user who started this may no longer do it: "+e.Msg)
	case e.Kind == apierror.CodeNotFound:
		return *bulkCancelled(bulkCodeHostGone, e.Msg)
	default:
		out.err = e.Msg
	}
	return out
}

// createHostReport stores the task that makes the report and starts it. The
// same request with the same id again answers with that task.
func (s *Service) createHostReport(ctx context.Context, c *Call, req *CreateHostReportRequest) (*BulkTaskView, error) {
	c.setMeta("commands", req.Commands)
	c.setMeta("values", req.Values)
	for _, name := range req.Sections {
		if !slices.Contains(reportSectionNames(), name) {
			return nil, Errorf(apierror.CodeInvalidArgument, "section must be one of %s", strings.Join(reportSectionNames(), ", "))
		}
	}
	if req.Values {
		if err := s.mayInProject(ctx, c.Caller, authz.InventorySecrets, c.Resource.ProjectID); err != nil {
			return nil, fromAuthz(err)
		}
	}
	asked := *req
	asked.ID = ""
	t := &storage.BulkTask{Kind: bulkKindHostReport, RetryOf: req.RetryOf}
	if req.ID != "" {
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "id must be a UUID")
		}
		t.ID = id.String()
	}
	view, err := s.startStoredTask(ctx, c, &BulkRequest{MaxConcurrency: 1}, t, asked, taskHosts([]*storage.Host{c.Host}))
	if errors.Is(err, storage.ErrBulkTaskExists) {
		return s.sameReportTask(ctx, c, t)
	}
	return view, err
}

// sameReportTask is the task with the id of t, if it is the same request.
func (s *Service) sameReportTask(ctx context.Context, c *Call, t *storage.BulkTask) (*BulkTaskView, error) {
	was, err := s.db.BulkTasks().Get(ctx, c.visible(), t.ID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read task", Err: err}
	}
	if err == nil && was.Kind == t.Kind && was.CreatedBy == t.CreatedBy && was.Request == t.Request {
		hosts, err := s.db.BulkTasks().Hosts(ctx, c.visible(), t.ID, storage.BulkHostFilter{})
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "read task", Err: err}
		}
		if len(hosts) == 1 && hosts[0].HostID == c.Host.ID {
			c.setMeta("task_id", t.ID)
			v := s.bulkTaskView(ctx, was, map[string]string{})
			return &v, nil
		}
	}
	return nil, Errorf(apierror.CodeConflict, "id was used for something else")
}

func (s *Service) retryHostReport(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var req CreateHostReportRequest
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &req) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	h, err := s.db.Hosts().GetByAgentID(ctx, agents[0])
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "agent lookup", Err: err}
	}
	req.HostTarget, req.RetryOf = HostTarget{Project: t.ProjectID, HostID: h.ID}, t.ID
	return s.CreateHostReport.Do(ctx, caller, &req)
}
