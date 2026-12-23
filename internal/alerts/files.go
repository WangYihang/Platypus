package alerts

import (
	"context"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// filesBaseline is the baseline of the watched files.
type filesBaseline struct {
	// Open are the changes that nobody has reviewed, by path; the value is the
	// id of the last one.
	Open map[string]string `json:"open"`
	// Many are the paths of the last alert about many.
	Many []string `json:"many,omitempty"`
}

// changedFiles raises the open changes that are new, and ends the alerts about
// files that have none any more. Neither says anything about the content.
func (e *Engine) changedFiles(ctx context.Context, in *input, base *filesBaseline, out *storage.AlertChanges) error {
	open, err := e.db.FileIntegrity().Open(ctx, in.host.ID)
	if err != nil {
		return err
	}
	now := map[string]string{}
	var fresh []*storage.FileVersion
	for _, v := range open {
		now[v.Path] = v.ID
		if base.Open[v.Path] != v.ID {
			fresh = append(fresh, v)
		}
	}
	for _, r := range in.of(storage.AlertFileChanged) {
		raise, many := in.changedOf(r, fresh)
		out.Raise = append(out.Raise, raise...)
		base.Many = lastMany(base.Many, many)
	}
	in.endChanged(base, now, out)
	base.Open = now
	return nil
}

// endChanged ends the alerts about files without an open change, which are
// not in now. A rule that no longer covers the host still ends its alerts.
func (in *input) endChanged(base *filesBaseline, now map[string]string, out *storage.AlertChanges) {
	reasons := map[string]string{}
	for path := range base.Open {
		if now[path] == "" {
			reasons[path] = "The change was accepted or undone."
		}
	}
	if manyEnded(&base.Many, func(path string) bool { return now[path] != "" }) {
		reasons[manyKey] = "The changes were accepted or undone."
	}
	for _, r := range in.all {
		if r.Kind != storage.AlertFileChanged {
			continue
		}
		for key, reason := range reasons {
			out.Resolve = append(out.Resolve, storage.AlertResolve{RuleID: r.ID, Subject: subject(in.host.ID, key), Reason: reason})
		}
	}
}

// changedOf are the alerts of r about changes, and the paths of those that are
// one alert together.
func (in *input) changedOf(r rule, changes []*storage.FileVersion) (out []storage.AlertRaise, many []string) {
	var wanted []newAlert
	for _, v := range changes {
		if r.wants(v.Severity) && v.SeenAt*1000 >= r.ActiveFrom {
			title, detail := fileText(v)
			wanted = append(wanted, newAlert{v.Path, v.Path, in.raise(r, v.Path, v.Severity, title, detail)})
		}
	}
	return in.together(r, wanted, "watched files changed")
}

// fileVerbs are the changes of a file in a title.
var fileVerbs = map[string]string{
	storage.ChangeAdded: "New watched file: ", storage.ChangeRemoved: "Watched file removed: ", storage.ChangeChanged: "Watched file changed: ",
}

func fileText(v *storage.FileVersion) (title, detail string) {
	at := func(unix int64) string { return utc(time.Unix(unix, 0)) }
	return fileVerbs[v.Change] + v.Path, fmt.Sprintf("It happened between %s and %s, and not by a package update.", at(v.AfterAt), at(v.SeenAt))
}

// previewFiles are the changes that are open now.
func previewFiles(ctx context.Context, db *storage.DB, r rule, out *Preview) error {
	found, total, hosts, err := db.FileIntegrity().OpenInScope(ctx, r.ProjectID, r.Scope, r.severities(), previewExamples)
	if err != nil {
		return err
	}
	out.Found, out.Hosts = total, hosts
	for _, v := range found {
		title, detail := fileText(&v.FileVersion)
		out.Examples = append(out.Examples, PreviewExample{HostID: v.HostID, Hostname: v.Hostname, Title: title, Detail: detail})
	}
	return nil
}
