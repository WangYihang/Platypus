package alerts

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// problemRules are the kinds of rules about what is broken, by the inventory
// kind that finds it.
var problemRules = map[string]string{
	storage.InventoryKindHardware: storage.AlertHostHealth,
	storage.InventoryKindServices: storage.AlertServiceFailed,
	storage.InventoryKindBackups:  storage.AlertBackupProblem,
}

// maxTogether is how many alerts of one rule about a host open at once. More
// are one alert, about manyKey.
const (
	maxTogether = 10
	manyKey     = "many"
)

// newAlert is an alert to open about key, which name says in a list.
type newAlert struct {
	key, name string
	alert     storage.AlertRaise
}

// together returns the alerts, or, when there are too many, one for all of them
// and their keys. title says how many there are.
func (in *input) together(r rule, all []newAlert, title func(n int) sentence.Text) (out []storage.AlertRaise, many []string) {
	if len(all) <= maxTogether {
		for _, n := range all {
			out = append(out, n.alert)
		}
		return out, nil
	}
	worst := all[0].alert.Severity
	names := make([]string, 3)
	for i, n := range all {
		many = append(many, n.key)
		if i < len(names) {
			names[i] = n.name
		}
		if storage.CompareSeverity(n.alert.Severity, worst) > 0 {
			worst = n.alert.Severity
		}
	}
	a := in.raise(r, manyKey, worst, title(len(all)),
		sentence.Of("and_more", "%s and %d more.", "names", strings.Join(names, ", "), "more", len(all)-len(names)))
	a.Count = int64(len(all))
	return []storage.AlertRaise{a}, many
}

// lastMany is what the active alert about manyKey is about: many, or old when
// there is no new one.
func lastMany(old, many []string) []string {
	if len(many) > 0 {
		return many
	}
	return old
}

// manyEnded says that nothing of many is there any more, and then forgets them.
func manyEnded(many *[]string, there func(key string) bool) bool {
	if len(*many) == 0 || slices.ContainsFunc(*many, there) {
		return false
	}
	*many = nil
	return true
}

// problemsBaseline is the baseline of a kind about health.
type problemsBaseline struct {
	// Head is not where releases with one alert for each check have it, so that
	// neither takes what the other knew for its own.
	Head kindHead `json:"head"`
	// Problems are those that nobody expects, by storage.Problem.Key.
	Problems severities `json:"problems"`
	Many     []string   `json:"many,omitempty"`
	// Findings are of those releases.
	Findings severities `json:"findings,omitempty"`
}

// problems raises what is broken since the last collection, or no longer marked
// as expected, and ends the alerts about what is repaired or expected.
func (e *Engine) problems(kind string) func(context.Context, *input, *problemsBaseline, *storage.AlertChanges) error {
	return func(ctx context.Context, in *input, base *problemsBaseline, out *storage.AlertChanges) error {
		head, found, err := e.readProblems(ctx, kind, in.host.ID)
		if err != nil {
			return err
		}
		if in.first && kind == storage.InventoryKindBackups {
			// Somebody just asked for a backup check, so its first result counts.
			in.first, base.Head.RulesVersion = false, head.RulesVersion
		}
		otherRules := head.RulesVersion != base.Head.RulesVersion
		now, expected := in.currentProblems(base, head, found)
		in.diffProblems(kind, base, now, expected, out)
		if otherRules {
			in.endPerCheck(kind, base, out)
		}
		base.Head, base.Problems = head, severities{}
		for key, f := range now {
			base.Problems[key] = f.severity
		}
		return nil
	}
}

// currentProblems returns the problems that nobody expects by their keys, and
// the subjects of those that somebody does.
func (in *input) currentProblems(base *problemsBaseline, head kindHead, found []*storage.Problem) (now map[string]currentFinding, expected map[string]bool) {
	now, expected = map[string]currentFinding{}, map[string]bool{}
	for _, p := range found {
		if p.Expected != nil {
			expected[subject(in.host.ID, p.Key())] = true
			continue
		}
		now[p.Key()] = currentFinding{
			severity: p.Severity, title: problemTitle(p), name: cmp.Or(p.Name, p.Title), detail: problemDetail(p),
			known: head.RulesVersion != base.Head.RulesVersion, unsure: len(base.Head.IncompleteReasons) > 0,
		}
	}
	if len(head.IncompleteReasons) == 0 {
		return now, expected
	}
	for key, was := range base.Problems {
		// What was not read may still be there.
		if now[key].severity == "" && !expected[subject(in.host.ID, key)] {
			now[key] = currentFinding{severity: was, known: true}
		}
	}
	return now, expected
}

func (in *input) diffProblems(kind string, base *problemsBaseline, now map[string]currentFinding, expected map[string]bool, out *storage.AlertChanges) {
	if in.first {
		return
	}
	title := func(n int) sentence.Text { return sentence.Of("problems_new", "%d new problems", "count", n) }
	for _, r := range in.of(problemRules[kind]) {
		raise, many := in.together(r, in.newFindings(r, base.Problems, now, foundByCollection(kind)), title)
		out.Raise = append(out.Raise, raise...)
		base.Many = lastMany(base.Many, many)
	}
	ended := manyEnded(&base.Many, func(key string) bool { return now[key].severity != "" })
	for _, r := range in.all {
		if r.Kind != problemRules[kind] {
			continue
		}
		over := in.endedFindings(r, base.Problems, now)
		for i := range over {
			if expected[over[i].Subject] {
				over[i].Reason = sentence.Of("problem_expected", "It was marked as expected.")
			}
		}
		if ended {
			over = append(over, r.over(subject(in.host.ID, manyKey), sentence.Of("problems_gone", "The problems are gone or expected.")))
		}
		out.Resolve = append(out.Resolve, over...)
	}
}

// endPerCheck ends the alerts of releases that had one for each check, whatever
// it found.
func (in *input) endPerCheck(kind string, base *problemsBaseline, out *storage.AlertChanges) {
	for _, r := range in.all {
		if r.Kind != problemRules[kind] {
			continue
		}
		for check := range base.Findings {
			out.Resolve = append(out.Resolve, r.over(subject(in.host.ID, check),
				sentence.Of("problems_per_part", "Problems are reported for each part now. See the page Problems.")))
		}
	}
	base.Findings = nil
}

func problemTitle(p *storage.Problem) sentence.Text {
	id := p.Kind + "." + p.Problem
	if p.Name == "" {
		return sentence.Finding(id, p.Title)
	}
	return sentence.Of("problem_of", "%s: %s", "finding", sentence.Word{ID: id, English: p.Title}, "name", p.Name)
}

func problemDetail(p *storage.Problem) sentence.Text {
	if p.Detail == "" {
		return nil
	}
	return sentence.Of("problem_detail", "%s.", "detail", strings.TrimSuffix(p.Detail, "."))
}

// readProblems reads the head of the last collection and what it found, all of
// one: errRewritten when it is not.
func (e *Engine) readProblems(ctx context.Context, kind, hostID string) (head kindHead, found []*storage.Problem, err error) {
	repo := e.db.KindFindings(kind)
	hash, err := repo.ContentHash(ctx, hostID)
	if errors.Is(err, storage.ErrNotFound) {
		return head, nil, errNoData
	}
	if err != nil {
		return head, nil, err
	}
	if found, err = e.db.Problems().OfHost(ctx, hostID, kind); err != nil {
		return head, nil, err
	}
	head, findings, err := readKind(ctx, repo, hostID, hash)
	if err == nil && len(found) == 0 && len(findings) > 0 {
		// Collected by a release without problems: the next one tells.
		err = errNoData
	}
	return head, found, err
}

// previewProblems are the problems there are now.
func previewProblems(ctx context.Context, db *storage.DB, r rule, out *Preview) error {
	f := storage.ProblemFilter{ProjectID: r.ProjectID, Scope: r.Scope, Severities: r.severities()}
	for kind, rule := range problemRules {
		if rule == r.Kind {
			f.Kinds = append(f.Kinds, kind)
		}
	}
	counts, err := db.Problems().Count(ctx, storage.AllHosts(), f)
	if err != nil {
		return err
	}
	found, _, err := db.Problems().List(ctx, storage.AllHosts(), f, false, storage.PageOpts{Limit: previewExamples})
	if err != nil {
		return err
	}
	out.Hosts = counts.Hosts
	for _, n := range counts.Kinds {
		out.Found += n
	}
	for _, p := range found {
		out.Examples = append(out.Examples, example(p.HostID, p.Hostname, problemTitle(p), sentence.Of("severity", "%s", "severity", p.Severity)))
	}
	return nil
}
