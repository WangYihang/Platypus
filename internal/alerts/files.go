package alerts

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// maxChangedFiles is how many changed files one scan opens an alert each for.
// More are one alert, about manyFiles.
const (
	maxChangedFiles = 10
	manyFiles       = "many"
)

// filesBaseline is the baseline of the watched files.
type filesBaseline struct {
	// Open are the changes that nobody has reviewed, by path; the value is the
	// id of the last one.
	Open map[string]string `json:"open"`
	// Many are the paths of the last alert about manyFiles.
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
		if len(many) > 0 {
			base.Many = many
		}
	}
	in.endChanged(base, now, out)
	base.Open = now
	return nil
}

// endChanged ends the alerts about files without an open change, which are
// not in now. A rule that no longer covers the host still ends its alerts.
func (in *input) endChanged(base *filesBaseline, now map[string]string, out *storage.AlertChanges) {
	reasons := map[string]sentence.Text{}
	for path := range base.Open {
		if now[path] == "" {
			reasons[path] = sentence.Of("change_settled", "The change was accepted or undone.")
		}
	}
	if len(base.Many) > 0 && !slices.ContainsFunc(base.Many, func(p string) bool { return now[p] != "" }) {
		reasons[manyFiles] = sentence.Of("changes_settled", "The changes were accepted or undone.")
		base.Many = nil
	}
	for _, r := range in.all {
		if r.Kind != storage.AlertFileChanged {
			continue
		}
		for key, reason := range reasons {
			out.Resolve = append(out.Resolve, r.over(subject(in.host.ID, key), reason))
		}
	}
}

// changedOf are the alerts of r about changes, and the paths of those that are
// one alert together.
func (in *input) changedOf(r rule, changes []*storage.FileVersion) (out []storage.AlertRaise, many []string) {
	worst := ""
	var wanted []*storage.FileVersion
	for _, v := range changes {
		if !r.wants(v.Severity) || v.SeenAt*1000 < r.ActiveFrom {
			continue
		}
		wanted = append(wanted, v)
		if worst == "" || storage.CompareSeverity(v.Severity, worst) > 0 {
			worst = v.Severity
		}
	}
	if len(wanted) <= maxChangedFiles {
		for _, v := range wanted {
			title, detail := fileText(v)
			out = append(out, in.raise(r, v.Path, v.Severity, title, detail))
		}
		return out, nil
	}
	for _, v := range wanted {
		many = append(many, v.Path)
	}
	a := in.raise(r, manyFiles, worst, sentence.Of("files_changed", "%d watched files changed", "count", len(wanted)),
		sentence.Of("and_more", "%s and %d more.", "names", strings.Join(many[:3], ", "), "more", len(many)-3))
	a.Count = int64(len(wanted))
	return []storage.AlertRaise{a}, many
}

func fileText(v *storage.FileVersion) (title, detail sentence.Text) {
	switch v.Change {
	case storage.ChangeAdded:
		title = sentence.Of("file_added", "New watched file: %s", "path", v.Path)
	case storage.ChangeRemoved:
		title = sentence.Of("file_removed", "Watched file removed: %s", "path", v.Path)
	default:
		title = sentence.Of("file_changed", "Watched file changed: %s", "path", v.Path)
	}
	at := func(unix int64) string { return utc(time.Unix(unix, 0)) }
	return title, sentence.Of("file_when", "It happened between %s and %s, and not by a package update.", "from", at(v.AfterAt), "to", at(v.SeenAt))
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
		out.Examples = append(out.Examples, example(v.HostID, v.Hostname, title, detail))
	}
	return nil
}
