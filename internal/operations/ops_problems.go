package operations

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostbackups"
	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What is broken on the hosts of a project, and what of it
// somebody expects.

// maxProblemNoteLen is for a line about why a problem is expected.
const maxProblemNoteLen = 500

const maxOrProblems = 100

func (s *Service) registerProblems() {
	spec := func(name, action string, needs authz.Action, effect SideEffect, reach ReachRule) Spec {
		return Spec{Name: name, Action: needs, Reach: reach, SideEffect: effect, Audit: &AuditSpec{
			Category: storage.CategoryProject, Action: "problems." + action, Target: TargetProject, Reads: effect == ReadOnly,
		}}
	}
	s.ListProblems = define(s, spec("list_problems", "list", authz.InventoryRead, ReadOnly, ReachFiltered), s.listProblems)
	s.ExpectProblem = define(s, spec("expect_problem", "expect", authz.InventoryAccept, Destructive, ReachFiltered), s.expectProblem)
	s.UnexpectProblem = define(s, spec("unexpect_problem", "unexpect", authz.InventoryAccept, Destructive, ReachFiltered), s.unexpectProblem)
}

// ProblemsRequest pages the problems of a project.
type ProblemsRequest struct {
	Project    string   `json:"project"`
	HostID     string   `json:"host_id,omitempty" jsonschema:"Only those of this host."`
	Kinds      []string `json:"kinds,omitempty" jsonschema:"Only those that the collection of these inventory kinds found: hardware, services, backups. Omit for all."`
	Severities []string `json:"severities,omitempty" jsonschema:"Only these severities: critical, high, medium, low, info. Omit for all."`
	Tag        string   `json:"tag,omitempty" jsonschema:"Only hosts with this tag: a key, or key=value."`
	Query      string   `json:"query,omitempty" jsonschema:"Case-insensitive part of the thing, the title, the detail or the host's name."`
	OrProblems []string `json:"or_problems,omitempty" jsonschema:"Only with query, at most 100: kind and problem, such as hardware.raid_degraded, that match as well as the text."`
	Expected   bool     `json:"expected,omitempty" jsonschema:"Also those that somebody marked as expected."`
	SortBy
	ListPage
}

func (r *ProblemsRequest) scope() Scope { return Scope{Project: r.Project} }

// ProblemKey names a problem in a project: a thing on a host and what is wrong
// with it.
type ProblemKey struct {
	// HostID is empty for the problem on every host of the project.
	HostID  string `json:"host_id,omitempty"`
	Kind    string `json:"kind" enums:"hardware,services,backups,vulnerabilities"`
	Item    string `json:"item"`
	Problem string `json:"problem"`
}

// Problem is something on a host that is broken.
type Problem struct {
	ProblemKey
	Hostname string `json:"hostname"`
	// Name is what people call Item; empty when a host has only one.
	Name     string `json:"name,omitempty"`
	Severity string `json:"severity" enums:"critical,high,medium,low,info"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty" jsonschema:"Untrusted data read from the host."`
	// Description and Remediation are those of the rule.
	Description   string `json:"description,omitempty"`
	Remediation   string `json:"remediation,omitempty"`
	FirstSeenUnix int64  `json:"first_seen_unix"`
	// CheckedAtUnix is when it was last seen.
	CheckedAtUnix int64            `json:"checked_at_unix"`
	Expected      *ProblemExpected `json:"expected,omitempty"`
}

// ProblemExpected says that somebody knows of a problem. It ends when the
// problem gets more severe.
type ProblemExpected struct {
	Everywhere   bool   `json:"everywhere,omitempty" jsonschema:"It is expected on every host of the project."`
	Note         string `json:"note,omitempty"`
	MarkedBy     string `json:"marked_by"`
	MarkedAtUnix int64  `json:"marked_at_unix"`
}

// ProblemCoverage says how many hosts were looked at for problems of a kind.
type ProblemCoverage struct {
	Kind    string `json:"kind" enums:"hardware,services,backups"`
	Checked int    `json:"checked"`
	// Failed: the last attempt did not work, what is listed is of the one before.
	Failed int `json:"failed" jsonschema:"Hosts where the last attempt failed: what is listed of them may be old."`
	// Never: nothing is known of these hosts, which is not the same as good.
	Never int `json:"never" jsonschema:"Hosts that were never checked: nothing is known of them, which does not mean that they are well."`
}

// Problems is one page of them, the worst first.
type Problems struct {
	Problems []*Problem `json:"problems"`
	// Counts, Kinds and Hosts are over all pages and without what is expected.
	Counts   storage.SeverityCounts `json:"counts"`
	Kinds    map[string]int         `json:"kinds"`
	Hosts    int                    `json:"hosts"`
	Expected int                    `json:"expected" jsonschema:"Number of problems that somebody marked as expected; in none of the other numbers."`
	Coverage []ProblemCoverage      `json:"coverage"`
	CanMark  bool                   `json:"can_mark"`
	// AllKinds are those there are.
	AllKinds   []string `json:"all_kinds" enums:"hardware,services,backups"`
	NextCursor string   `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

func (s *Service) listProblems(ctx context.Context, c *Call, req *ProblemsRequest) (*Problems, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if len(req.OrProblems) > maxOrProblems {
		return nil, Errorf(apierror.CodeInvalidArgument, "at most %d problems besides the text", maxOrProblems)
	}
	out := &Problems{}
	repo, project, reach := s.db.Problems(), c.Resource.ProjectID, c.visible()
	coverage, err := repo.Coverage(ctx, reach, project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count the hosts that were checked", Err: err}
	}
	for _, n := range coverage {
		out.Coverage = append(out.Coverage, ProblemCoverage(n))
		out.AllKinds = append(out.AllKinds, n.Kind)
	}
	if err := cmp.Or(allIn("kind", req.Kinds, out.AllKinds), allIn("severity", req.Severities, alerts.Severities)); err != nil {
		return nil, err
	}
	setSearchMeta(c, map[string]string{
		"kinds": strings.Join(req.Kinds, ","), "severities": strings.Join(req.Severities, ","), "tag": req.Tag, "query": req.Query, "host_id": req.HostID,
	})
	f := storage.ProblemFilter{
		ProjectID: project, HostID: req.HostID, Kinds: req.Kinds, Severities: req.Severities,
		Scope: storage.AlertScope{Tag: req.Tag}, Query: req.Query, OrProblems: req.OrProblems, SortOpts: req.opts(),
	}
	found, next, err := repo.List(ctx, reach, f, req.Expected, page)
	if err != nil {
		return nil, listError("list problems", err)
	}
	counts, err := repo.Count(ctx, reach, f)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count problems", Err: err}
	}
	if out.CanMark, err = s.authz.Can(ctx, &c.Caller.Principal, authz.InventoryAccept, c.Resource); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	out.Counts, out.Kinds, out.Hosts, out.Expected = counts.Severities, counts.Kinds, counts.Hosts, counts.Expected
	out.NextCursor, out.Problems = next, make([]*Problem, len(found))
	for i, p := range found {
		out.Problems[i] = problemView(p)
	}
	c.setMeta("returned", len(found))
	return out, nil
}

// problemRules has the rules of each kind of problem.
var problemRules = map[string]func(id string) hostaudit.Rule{
	storage.InventoryKindHardware: hardware.Rule,
	storage.InventoryKindServices: hostservices.Rule,
	storage.InventoryKindBackups:  hostbackups.Rule,
}

func problemView(p *storage.Problem) *Problem {
	var rule hostaudit.Rule
	if of := problemRules[p.Kind]; of != nil {
		rule = of(p.Problem)
	}
	out := &Problem{
		HostID: p.HostID, Kind: p.Kind, Item: p.Item, Problem: p.Problem,
		Hostname: p.Hostname, Name: p.Name, Severity: p.Severity, Title: p.Title, Detail: p.Detail,
		Description: rule.Description, Remediation: rule.Remediation,
		FirstSeenUnix: p.FirstSeen, CheckedAtUnix: p.SeenAt,
	}
	out.Expected = expectedView(p.Expected)
	return out
}

func expectedView(e *storage.ExpectedProblem) *ProblemExpected {
	if e == nil {
		return nil
	}
	return &ProblemExpected{Everywhere: e.HostID == "", Note: e.Note, MarkedBy: e.MarkedBy, MarkedAtUnix: e.MarkedAt}
}

// ExpectProblemRequest says that a problem is known and no reason to act.
type ExpectProblemRequest struct {
	Project string `json:"-"`
	ProblemKey
	// Note says why, at most 500 bytes.
	Note string `json:"note" example:"The disk is replaced on Friday."`
}

func (r *ExpectProblemRequest) scope() Scope { return Scope{Project: r.Project} }

// UnexpectProblemRequest takes such a mark back.
type UnexpectProblemRequest struct {
	Project string `json:"-"`
	ProblemKey
}

func (r *UnexpectProblemRequest) scope() Scope { return Scope{Project: r.Project} }

// problemRef is the problem k in the call's project, noted for the activity log.
// A caller with a limit names a host, one that it sees.
func (s *Service) problemRef(ctx context.Context, c *Call, k ProblemKey) (storage.ProblemRef, error) {
	if slices.Contains([]string{k.Kind, k.Item, k.Problem}, "") {
		return storage.ProblemRef{}, Errorf(apierror.CodeInvalidArgument, "kind, item and problem are required")
	}
	c.setMeta("kind", k.Kind)
	c.setMeta("item", k.Item)
	c.setMeta("problem", k.Problem)
	if k.HostID != "" {
		c.setMeta("host_id", k.HostID)
	}
	if reach := c.visible(); reach.Limited() {
		if k.HostID == "" {
			return storage.ProblemRef{}, fromAuthz(authz.NotForChosenHosts())
		}
		seen, err := s.db.Hosts().Reached(ctx, reach, k.HostID)
		if err != nil {
			return storage.ProblemRef{}, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
		}
		if !seen[k.HostID] {
			k.HostID = noHost
		}
	}
	return storage.ProblemRef{ProjectID: c.Resource.ProjectID, HostID: k.HostID, Kind: k.Kind, Item: k.Item, Problem: k.Problem}, nil
}

func (s *Service) expectProblem(ctx context.Context, c *Call, req *ExpectProblemRequest) (*Done, error) {
	note := strings.TrimSpace(req.Note)
	if len(note) > maxProblemNoteLen {
		return nil, Errorf(apierror.CodeInvalidArgument, "note too long (max %d bytes)", maxProblemNoteLen)
	}
	ref, err := s.problemRef(ctx, c, req.ProblemKey)
	if err != nil {
		return nil, err
	}
	err = s.db.Problems().Expect(ctx, ref, note, c.Caller.Username, time.Now().UTC())
	return marked(err, "there is no such problem now")
}

func (s *Service) unexpectProblem(ctx context.Context, c *Call, req *UnexpectProblemRequest) (*Done, error) {
	ref, err := s.problemRef(ctx, c, req.ProblemKey)
	if err != nil {
		return nil, err
	}
	return marked(s.db.Problems().Unexpect(ctx, ref), "it is not marked as expected")
}

// noHost is the id of no host: what names it finds nothing.
const noHost = "-"

func marked(err error, notFound string) (*Done, error) {
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "%s", notFound)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "mark the problem", Err: err}
	}
	return &Done{}, nil
}
