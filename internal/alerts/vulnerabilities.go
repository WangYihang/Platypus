package alerts

import (
	"context"
	"errors"
	"strings"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// vulnerabilitiesBaseline is the baseline of the known vulnerabilities (#603).
type vulnerabilitiesBaseline struct {
	// Packages have some that an update repairs, by the worst of each.
	Packages severities `json:"packages"`
	// Since is when the newest of them became known.
	Since int64    `json:"since"`
	Many  []string `json:"many,omitempty"`
	// Off: the host was not compared, so what is found next is not new.
	Off bool `json:"off,omitempty"`
}

// vulnerabilities raises the packages with a vulnerability that became known, or
// that came to the host, and ends the alerts about those without one.
func (e *Engine) vulnerabilities(ctx context.Context, in *input, base *vulnerabilitiesBaseline, out *storage.AlertChanges) error {
	repo := e.db.Vulnerabilities()
	check, err := repo.Check(ctx, in.host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return errNoData
	}
	if err != nil {
		return err
	}
	found, err := repo.OfHost(ctx, in.host.ID)
	if err != nil {
		return err
	}
	if again, err := repo.Check(ctx, in.host.ID); err != nil || *again != *check {
		return errors.Join(err, errRewritten)
	}
	off := check.State != storage.VulnerabilitiesCompared && check.State != storage.VulnerabilitiesOldPlugin
	next := vulnerabilitiesBaseline{Packages: severities{}, Since: base.Since, Many: base.Many, Off: off}
	for _, v := range found {
		if next.Packages[v.Package] == "" {
			next.Packages[v.Package] = v.Severity // the worst comes first
		}
		next.Since = max(next.Since, v.Since)
	}
	if !in.first && !base.Off {
		if !off {
			next.Many = in.newVulnerable(base, found, out)
		}
		in.endVulnerable(base, &next, out)
	}
	*base = next
	return nil
}

// newVulnerable raises what is new in found and returns the packages that one
// alert is about.
func (in *input) newVulnerable(base *vulnerabilitiesBaseline, found []storage.HostVulnerability, out *storage.AlertChanges) []string {
	many := base.Many
	for _, r := range in.of(storage.AlertVulnerabilityNew) {
		raise, keys := in.together(r, in.newFindings(r, severities{}, r.newVulnerable(base, found), sentence.Of("vulnerability_repair", "An update of the package repairs it.")),
			func(n int) sentence.Text {
				return sentence.Of("vulnerabilities_new", "New vulnerabilities in %d packages", "count", n)
			})
		out.Raise = append(out.Raise, raise...)
		many = lastMany(many, keys)
	}
	return many
}

// newVulnerable are the packages with something that r wants and that is new.
func (r *rule) newVulnerable(base *vulnerabilitiesBaseline, found []storage.HostVulnerability) map[string]currentFinding {
	now, ids := map[string]currentFinding{}, map[string][]string{}
	for _, v := range found {
		if !r.wants(v.Severity) || r.wants(base.Packages[v.Package]) && v.Since <= base.Since {
			continue
		}
		if ids[v.Package] == nil {
			now[v.Package] = currentFinding{severity: v.Severity, name: v.Package, title: sentence.Of("vulnerability_new", "New vulnerability in %s", "package", v.Package)}
		}
		ids[v.Package] = append(ids[v.Package], v.ID)
	}
	for name, f := range now {
		f.detail = sentence.Of("vulnerability_ids", "%s.", "names", strings.Join(ids[name], ", "))
		if more := len(ids[name]) - 3; more > 0 {
			f.detail = sentence.Of("and_more", "%s and %d more.", "names", strings.Join(ids[name][:3], ", "), "more", more)
		}
		now[name] = f
	}
	return now
}

func (in *input) endVulnerable(base, next *vulnerabilitiesBaseline, out *storage.AlertChanges) {
	now := map[string]currentFinding{}
	for name, severity := range next.Packages {
		now[name] = currentFinding{severity: severity}
	}
	reason := sentence.Of("vulnerability_gone", "The package has no such vulnerability any more, or it is expected.")
	if next.Off {
		reason = sentence.Of("vulnerabilities_off", "The packages of the host are no longer compared with known vulnerabilities.")
	}
	ended := manyEnded(&next.Many, func(key string) bool { return next.Packages[key] != "" })
	for _, r := range in.all {
		if r.Kind != storage.AlertVulnerabilityNew {
			continue
		}
		over := in.endedFindings(r, base.Packages, now)
		if ended {
			over = append(over, r.over(subject(in.host.ID, manyKey), reason))
		}
		for i := range over {
			over[i].Reason = reason
		}
		out.Resolve = append(out.Resolve, over...)
	}
}

// previewVulnerabilities are the packages with some that there are now.
func previewVulnerabilities(ctx context.Context, db *storage.DB, r rule, out *Preview) (err error) {
	f := storage.VulnerabilityFilter{ProjectID: r.ProjectID, Scope: r.Scope, Severities: r.severities(), Repaired: true}
	var found []storage.HostVulnerablePackage
	found, out.Found, out.Hosts, err = db.Vulnerabilities().OnHosts(ctx, storage.AllHosts(), f, previewExamples)
	for _, v := range found {
		out.Examples = append(out.Examples, example(v.HostID, v.Hostname, sentence.Of("vulnerabilities_in", "Vulnerabilities in %s", "package", v.Package),
			sentence.Of("severity", "%s", "severity", v.Severity)))
	}
	return err
}
