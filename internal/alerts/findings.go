package alerts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// severities by finding, within one source of a host.
type severities map[string]string

// currentFinding is a finding the source has now.
type currentFinding struct {
	severity string
	title    sentence.Text
	// name is the thing in a list, detail what is wrong with it, for a problem.
	name   string
	detail sentence.Text
	// known: it joins the baseline without an alert.
	known bool
	// unsure: the last result was incomplete and may have left it out.
	unsure bool
}

// diffFindings raises the findings that are new or got worse since old
// and resolves those that are gone, or no longer as severe as a rule
// wants. kind is that of the rules, from says where the findings come from.
func (in *input) diffFindings(kind string, old severities, now map[string]currentFinding, from sentence.Text, out *storage.AlertChanges) {
	if in.first {
		return
	}
	for _, r := range in.of(kind) {
		for _, n := range in.newFindings(r, old, now, from) {
			out.Raise = append(out.Raise, n.alert)
		}
	}
	// A rule that no longer covers the host still ends its alerts.
	for _, r := range in.all {
		if r.Kind == kind {
			out.Resolve = append(out.Resolve, in.endedFindings(r, old, now)...)
		}
	}
}

// newFindings are the alerts of r about what is new or got worse, the worst
// first.
func (in *input) newFindings(r rule, old severities, now map[string]currentFinding, from sentence.Text) []newAlert {
	var out []newAlert
	for id, f := range now {
		if f.known || !r.wants(f.severity) || storage.CompareSeverity(f.severity, old[id]) <= 0 {
			continue
		}
		detail := f.detail.And(from)
		if old[id] != "" {
			detail = detail.And(sentence.Of("was_severity", "It was %s before.", "severity", old[id]))
		} else if f.unsure {
			detail = detail.And(sentence.Of("finding_maybe_older", "The last result was incomplete, so the finding may be older."))
		}
		out = append(out, newAlert{id, f.name, in.raise(r, id, f.severity, f.title, detail)})
	}
	slices.SortFunc(out, func(a, b newAlert) int {
		return cmp.Or(storage.CompareSeverity(b.alert.Severity, a.alert.Severity), strings.Compare(a.key, b.key))
	})
	return out
}

// wants reports whether a rule on findings is about this severity.
func (r rule) wants(severity string) bool {
	return severity != "" && storage.CompareSeverity(severity, r.MinSeverity) >= 0
}

func (in *input) endedFindings(r rule, old severities, now map[string]currentFinding) []storage.AlertResolve {
	var out []storage.AlertResolve
	for id, was := range old {
		is := now[id].severity
		// One that is gone ends its alert also when the rule was changed
		// and no longer wants it.
		if r.wants(is) || is != "" && !r.wants(was) {
			continue
		}
		reason := sentence.Of("finding_gone", "The finding is gone.")
		if is != "" {
			reason = sentence.Of("finding_less_severe", "The finding is only %s now.", "severity", is)
		}
		out = append(out, r.over(subject(in.host.ID, id), reason))
	}
	return out
}

// ---------- security scan ----------

// scanBaseline is the baseline of the security scan: the findings of
// every check that has run, by check.
type scanBaseline struct {
	Checks map[string]severities `json:"checks"`
}

// scanCheck is an entry of storage.SecurityScan.ChecksJSON.
type scanCheck struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (e *Engine) securityScan(ctx context.Context, in *input, base *scanBaseline, out *storage.AlertChanges) error {
	scan, findings, err := e.db.SecurityScans().LatestForHost(ctx, in.host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return errNoData
	}
	if err != nil {
		return err
	}
	ssh, err := e.db.SecurityScans().InventoryForHost(ctx, storage.AllHosts(), in.host.ID)
	if err != nil {
		return err
	}
	var checks []scanCheck
	if scan.ChecksJSON != "" {
		if err := json.Unmarshal([]byte(scan.ChecksJSON), &checks); err != nil {
			return fmt.Errorf("checks of scan %s: %w", scan.ID, err)
		}
	}
	ran, failed := checksRun(checks, findings)
	old := severities{}
	for check, found := range base.Checks {
		maps.Copy(old, found)
		if scan.Error != "" && ran[check] == nil {
			failed[check] = true
		}
	}
	// The SSH audit has these. When it no longer does, they are those of
	// a check that has not run before.
	if ssh.Replaces {
		delete(ran, storage.SSHConfigCheckID)
		delete(failed, storage.SSHConfigCheckID)
	}
	in.diffFindings(storage.AlertFindingNew, old, base.next(ran, failed, findings),
		sentence.Of("found_by_scan", "Found by the security scan."), out)
	return nil
}

// next makes the checks that ran, with what they found, the baseline. A
// check that failed keeps its findings; one that is no longer there has
// none.
func (base *scanBaseline) next(ran map[string]severities, failed map[string]bool, findings []*storage.SecurityFinding) map[string]currentFinding {
	now := map[string]currentFinding{}
	for check, found := range base.Checks {
		if !failed[check] {
			continue
		}
		ran[check] = found
		for id, severity := range found {
			now[id] = currentFinding{severity: severity, known: true}
		}
	}
	for _, f := range findings {
		if ran[f.CheckID] == nil || storage.CompareSeverity(f.Severity, now[f.FindingID].severity) <= 0 {
			continue
		}
		now[f.FindingID] = currentFinding{severity: f.Severity, title: sentence.Finding(f.FindingID, f.Title), known: base.Checks[f.CheckID] == nil}
		ran[f.CheckID][f.FindingID] = f.Severity
	}
	base.Checks = ran
	return now
}

// checksRun has an entry in ran for every check that ran and names those
// that failed.
func checksRun(checks []scanCheck, findings []*storage.SecurityFinding) (ran map[string]severities, failed map[string]bool) {
	ran, failed = map[string]severities{}, map[string]bool{}
	for _, c := range checks {
		if c.Status == "error" {
			failed[c.ID] = true
		} else {
			ran[c.ID] = severities{}
		}
	}
	for _, f := range findings {
		// A check without an entry of its own ran, if it found something.
		if ran[f.CheckID] == nil && !failed[f.CheckID] {
			ran[f.CheckID] = severities{}
		}
	}
	return ran, failed
}

// ---------- SSH audit ----------

// sshBaseline is the baseline of the SSH audit.
type sshBaseline struct {
	// Hash is the content of the audit it is of, RulesVersion that of the
	// rules that judged it.
	Hash         string `json:"hash"`
	RulesVersion int    `json:"rules_version"`
	// Incomplete: the audit left something out.
	Incomplete bool `json:"incomplete,omitempty"`
	// Keys are the fingerprints each account accepts. A key stays when
	// its account could not be read in full.
	Keys map[string][]string `json:"keys"`
	// Unread are the accounts that could not be read in full; Unreached
	// says that there are more, whose names are not known.
	Unread    []string   `json:"unread,omitempty"`
	Unreached bool       `json:"unreached,omitempty"`
	Findings  severities `json:"findings"`
}

func (e *Engine) sshAudit(ctx context.Context, in *input, base *sshBaseline, out *storage.AlertChanges) error {
	repo := e.db.SSHAudits()
	hash, err := repo.ContentHash(ctx, in.host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return errNoData
	}
	if err != nil {
		return err
	}
	was := *base
	if in.first || hash != base.Hash {
		if err := e.sshKeys(ctx, in, base, out); err != nil {
			return err
		}
	}
	// The findings also depend on the other hosts' keys, so they can
	// change when the audit did not.
	findings, _, err := repo.Findings(ctx, storage.AllHosts(), in.host.ID)
	if err != nil {
		return err
	}
	// Everything has to be of one audit: keys that are missing from the
	// next one must not be taken as removed by this one.
	if again, err := repo.ContentHash(ctx, in.host.ID); err != nil || again != hash {
		return errors.Join(err, errRewritten)
	}
	base.Hash = hash
	base.Findings = in.auditFindings(base.Findings, findings, auditDiff{
		rule: storage.AlertFindingNew, from: sentence.Of("found_by_ssh_audit", "Found by the SSH audit."), otherRules: was.RulesVersion != base.RulesVersion,
		unsure: was.Incomplete, hidden: func(string) bool { return base.Incomplete },
	}, out)
	return nil
}

// auditDiff is what matters for comparing the findings of two audits.
type auditDiff struct {
	// rule is the kind of the rules on these findings.
	rule string
	from sentence.Text
	// otherRules judged the last one.
	otherRules bool
	// unsure: the last one may have left out what is new in this one.
	unsure bool
	// hidden says whether this one may have left out a finding.
	hidden func(id string) bool
}

// auditFindings compares an audit's findings with old and returns the next
// baseline.
func (in *input) auditFindings(old severities, findings []*storage.AuditFinding, d auditDiff, out *storage.AlertChanges) severities {
	now := map[string]currentFinding{}
	for _, f := range findings {
		// With other rules a finding may be new only because of them.
		now[f.CheckID] = currentFinding{severity: f.Severity, title: sentence.Finding(f.CheckID, f.Title), known: d.otherRules, unsure: d.unsure}
	}
	for id, was := range old {
		// What was not read may still be there.
		if storage.CompareSeverity(was, now[id].severity) > 0 && d.hidden(id) {
			now[id] = currentFinding{severity: was, known: true}
		}
	}
	in.diffFindings(d.rule, old, now, d.from, out)
	next := severities{}
	for id, f := range now {
		next[id] = f.severity
	}
	return next
}

// ---------- the other inventory kinds ----------

// kindBaseline is the baseline of a kind that storage.HasFindings.
type kindBaseline struct {
	// Hash is the content of the collection it is of.
	Hash string `json:"hash"`
	kindHead
	Findings severities `json:"findings"`
	// Silent has, by finding, the container runtimes that did not answer
	// when it was last seen, so it is not from them.
	Silent map[string][]string `json:"silent,omitempty"`
}

// kindHead is what matters here of a collection's head, which every kind
// has in its payload.
type kindHead struct {
	RulesVersion int `json:"rules_version"`
	// IncompleteReasons are why the collection is incomplete, one for each
	// runtime that did not answer.
	IncompleteReasons []string `json:"incomplete_reasons,omitempty"`
	// OwnersMissing: the rules about owners could not judge.
	OwnersMissing bool `json:"owners_missing,omitempty"`
	// Runtimes are those of the containers.
	Runtimes []containers.Runtime `json:"runtimes,omitempty"`
}

// silent names the runtimes that did not answer. other says that the
// collection left out something else as well.
func (h kindHead) silent() (runtimes []string, other bool) {
	for _, r := range h.Runtimes {
		if r.Unanswered() {
			runtimes = append(runtimes, r.Runtime)
		}
	}
	return runtimes, len(h.IncompleteReasons) > len(runtimes)
}

// lacks says whether all does not have one of names.
func lacks(all, names []string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(all, n) })
}

func foundByCollection(kind string) sentence.Text {
	return sentence.Of("found_by_collection", "Found by the collection of %s.", "kind", sentence.Word{ID: kind, English: strings.ReplaceAll(kind, "_", " ")})
}

// kindFindings evaluates the findings of an inventory kind.
func (e *Engine) kindFindings(kind string) func(context.Context, *input, *kindBaseline, *storage.AlertChanges) error {
	return func(ctx context.Context, in *input, base *kindBaseline, out *storage.AlertChanges) error {
		repo := e.db.KindFindings(kind)
		hash, err := repo.ContentHash(ctx, in.host.ID)
		if errors.Is(err, storage.ErrNotFound) {
			return errNoData
		}
		// The findings follow from the content alone.
		if err != nil || !in.first && hash == base.Hash {
			return err
		}
		head, findings, err := readKind(ctx, repo, in.host.ID, hash)
		if err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
		was, wasOther := base.silent()
		silent, other := head.silent()
		next := in.auditFindings(base.Findings, findings, auditDiff{
			rule:       storage.AlertFindingNew,
			from:       foundByCollection(kind),
			otherRules: head.RulesVersion != base.RulesVersion || base.OwnersMissing && !head.OwnersMissing,
			unsure:     wasOther || lacks(silent, was),
			hidden:     func(id string) bool { return other || lacks(base.Silent[id], silent) },
		}, out)
		base.Silent = silentAt(base.Silent, next, findings, silent)
		base.Hash, base.kindHead, base.Findings = hash, head, next
		return nil
	}
}

// silentAt is the next kindBaseline.Silent: silent for the findings that
// were seen as next has them, and what old has for those that were kept.
func silentAt(old map[string][]string, next severities, seen []*storage.AuditFinding, silent []string) map[string][]string {
	out := map[string][]string{}
	for id := range next {
		out[id] = old[id]
	}
	for _, f := range seen {
		if f.Severity == next[f.CheckID] {
			out[f.CheckID] = silent
		}
	}
	maps.DeleteFunc(out, func(_ string, runtimes []string) bool { return len(runtimes) == 0 })
	return out
}

// readKind reads the collection whose content is hash. As in sshAudit,
// everything has to be of one: errRewritten when it is not.
func readKind(ctx context.Context, repo *storage.KindFindingsRepo, hostID, hash string) (head kindHead, findings []*storage.AuditFinding, err error) {
	snap, err := repo.Get(ctx, hostID)
	if err != nil {
		return head, nil, err
	}
	if err := json.Unmarshal(snap.Payload, &head); err != nil {
		return head, nil, err
	}
	if findings, err = repo.Findings(ctx, hostID); err != nil {
		return head, nil, err
	}
	again, err := repo.ContentHash(ctx, hostID)
	if err == nil && (snap.ContentHash != hash || again != hash) {
		err = errRewritten
	}
	return head, findings, err
}

// sshKeys compares the keys the accounts accept.
func (e *Engine) sshKeys(ctx context.Context, in *input, base *sshBaseline, out *storage.AlertChanges) error {
	snap, err := e.db.SSHAudits().Get(ctx, in.host.ID)
	if err != nil {
		return err
	}
	var audit sshaudit.Audit
	if err := json.Unmarshal(snap.Payload, &audit); err != nil {
		return fmt.Errorf("ssh audit: %w", err)
	}
	keys, err := e.db.SSHAudits().AuthorizedKeys(ctx, in.host.ID)
	if err != nil {
		return err
	}
	now := map[string][]string{}
	for _, k := range keys {
		if slices.Contains(now[k.User], k.Fingerprint) {
			continue
		}
		now[k.User] = append(now[k.User], k.Fingerprint)
		if !in.first && !slices.Contains(base.Keys[k.User], k.Fingerprint) {
			out.Raise = append(out.Raise, in.newKey(base, k)...)
		}
	}
	unread := audit.UnreadAccounts()
	for user, had := range base.Keys {
		if audit.Incomplete || slices.Contains(unread, user) {
			now[user] = append(now[user], had...)
		}
	}
	for user, fps := range now {
		slices.Sort(fps)
		now[user] = slices.Compact(fps)
	}
	base.Keys, base.Unread = now, unread
	base.Unreached = len(audit.Accounts) < audit.UsersTotal || len(audit.MissingUsers) < audit.MissingUsersTotal
	base.Incomplete, base.RulesVersion = audit.Incomplete, audit.RulesVersion
	return nil
}

// newKey is the alert about a key that is not in the baseline.
func (in *input) newKey(base *sshBaseline, k storage.AuthorizedKey) []storage.AlertRaise {
	title := sentence.Of("ssh_key_new", "New SSH key for %s", "user", k.User)
	detail := sentence.Of("ssh_key_accepted", "The account accepts the key %s (%s).", "fingerprint", k.Fingerprint, "type", k.KeyType)
	if slices.Contains(base.Unread, k.User) || base.Unreached && base.Keys[k.User] == nil {
		title = sentence.Of("ssh_key_first_seen", "SSH key of %s seen for the first time", "user", k.User)
		detail = detail.And(sentence.Of("ssh_key_maybe_older", "The last audit did not read all keys of this account, so the key may be older."))
	}
	var out []storage.AlertRaise
	for _, r := range in.of(storage.AlertSSHKeyAdded) {
		out = append(out, in.raise(r, k.User+" "+k.Fingerprint, r.Severity, title, detail))
	}
	return out
}
