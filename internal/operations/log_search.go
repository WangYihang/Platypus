package operations

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"errors"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

//go:embed log_search.sh
var logSearchScript string

const (
	// logSearchOfHost is how long a host reads, and logSearchGrace how much
	// later its answer may come.
	logSearchOfHost = 30 * time.Second
	logSearchGrace  = 5 * time.Second
	// maxLogSearchBytes is how much text is kept of a host.
	maxLogSearchBytes = 1 << 20
	// maxLogSearchEntry is more than a host sends of an entry, and
	// logSearchMargin what it sends of a cut one only for the masking: what
	// makes a secret can be behind the cut.
	maxLogSearchEntry = 96 << 10
	logSearchMargin   = 4000
	// maxLogSearchRead is how much of its files a host reads.
	maxLogSearchRead = 256 << 20
)

// errLogsEnough ends the reading of a host of which there is enough.
var errLogsEnough = errors.New("enough entries")

// searchHostLogs looks through the logs of h.
func (s *Service) searchHostLogs(ctx context.Context, h *storage.Host, red *inventory.Redactor, req *LogSearchRequest) *LogSearchHost {
	out := &LogSearchHost{HostID: h.ID, AgentID: h.AgentID, Hostname: h.Hostname, State: "failed", Entries: []LogEntry{}}
	switch {
	case ctx.Err() != nil:
		out.Code = "not_reached"
		return out
	case h.OS != "" && h.OS != "linux":
		out.Code = string(apierror.CodeUnsupported)
		return out
	case lookOnly(h.AgentSupport): // reading them needs a command
		out.Code = bulkCodeLookOnly
		return out
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	most := max(1, min(maxLogSearchOfHost, maxLogSearchEntries/len(req.Agents)))
	r := &logFinds{host: out, req: req, red: red, most: most, reading: req.Source == LogSourceJournal, now: s.now(), zone: time.UTC, enough: func() { stop(errLogsEnough) }}
	var said []byte
	masks := ""
	if red.Level() != inventory.RedactNone {
		masks = "1"
	}
	run := &v2pb.ProcessOpenRequest{Command: containerProgram, Args: append(slices.Clone(containerEnv),
		// It asks for its own text, to run itself in a group of its own.
		"sh", "-c", `script=$1; shift; eval "$script"`, "platypus-logs", logSearchScript,
		req.Source, req.Name, strconv.FormatInt(req.Since.Unix(), 10), strconv.FormatInt(req.Until.Unix()+1, 10),
		strconv.Itoa(most), strconv.Itoa(int(logSearchOfHost.Seconds())), strconv.Itoa(maxLogSearchRead), masks,
	)}
	rctx, cancel := context.WithTimeout(ctx, logSearchOfHost+logSearchGrace)
	defer cancel()
	// A role with a user of the hosts is refused. The text is not an argument: every user of a host can read those.
	_, err := s.readProcess(rctx, h, authz.AsAgent(), run, []byte(req.Text+"\n"), r.write, func(p []byte) {
		said = append(said, p[:min(len(p), maxLogLine-len(said))]...)
	})
	r.finish(err, string(said))
	return out
}

// logFinds reads what log_search.sh prints.
type logFinds struct {
	host   *LogSearchHost
	req    *LogSearchRequest
	red    *inventory.Redactor
	most   int
	now    time.Time
	zone   *time.Location
	enough func()

	line  []byte
	entry *strings.Builder // the entry being read
	cut   string           // "", cut or middle
	bytes int
	// source is the file or the runtime being read, notes what was said of it.
	source string
	notes  map[byte]string
	// hidden: an entry of it was left out, as the text is in a masked secret.
	// Nothing in the answer may come from that.
	hidden bool
	// back is until when everything was read, oldest the last entry not hidden.
	back, oldest time.Time
	files        int
	// reading: the end of what is read has not come.
	reading bool
	// between: what comes next is about no source.
	between, ended, over bool
}

func (r *logFinds) write(p []byte) {
	for !r.over {
		line, rest, whole := bytes.Cut(p, []byte("\n"))
		r.line = append(r.line, line[:min(len(line), max(0, maxLogSearchEntry-len(r.line)))]...)
		if !whole {
			return
		}
		r.take(string(r.line))
		r.line, p = r.line[:0], rest
	}
}

func (r *logFinds) take(line string) {
	if !strings.HasPrefix(line, "\x01") {
		if r.entry != nil && r.entry.Len() < maxLogSearchEntry {
			r.entry.WriteString(line + "\n")
		}
		return
	}
	r.endEntry()
	if r.over || len(line) < 2 {
		return
	}
	kind, value := line[1], line[2:]
	switch kind {
	case 'E':
		r.entry, r.cut = &strings.Builder{}, value
	case 'O':
		if t, err := time.Parse("-0700", value); err == nil {
			r.zone = t.Location()
		}
	case 'F', 'D':
		r.source, r.notes, r.between, r.hidden = value, nil, false, false
		r.reading = true
		r.files++
	case 'G':
		r.host.Skipped, r.reading = true, false
	case '!':
		r.host.Code, r.over = value, true
	case 'X':
		r.endAll()
	default:
		r.note(kind, value)
	}
}

func (r *logFinds) endAll() {
	r.ended = true
	if _, late := r.notes['T']; late && !r.between {
		r.stop("time", r.back, time.Time{})
	} else if r.reading {
		r.stop("error", r.back, time.Time{}) // a program there failed
	}
}

func (r *logFinds) note(kind byte, value string) {
	if r.notes == nil {
		r.notes = map[byte]string{}
	}
	r.notes[kind] = value
	switch {
	case kind == 'Z':
		r.endSource()
		r.between, r.reading = true, false
	case r.between && kind == 'B':
		r.stop("read", r.back, time.Time{})
	case r.between && kind == 'T':
		r.stop("time", r.back, time.Time{})
	}
}

// at is the time of a line of the source that is read.
func (r *logFinds) at(line string) time.Time {
	switch r.req.Source {
	case LogSourceJournal:
		if m := journalLine.FindStringSubmatch(line); m != nil {
			return unixTime(m[1], m[2])
		}
	case LogSourceContainer:
		stamp, _, _ := strings.Cut(line, " ")
		return known(time.Parse(time.RFC3339Nano, stamp))
	case LogSourceFile:
		return logTime(line, r.zone, r.now)
	}
	return time.Time{}
}

// endSource says how far the search of a file, a container or the journal came.
func (r *logFinds) endSource() {
	first, last := r.at(r.notes['A']), r.at(r.notes['Z'])
	why, more := r.notes['M']
	_, large := r.notes['B']
	_, late := r.notes['T']
	_, failed := r.notes['R']
	switch {
	case failed:
		r.stop("error", r.back, time.Time{})
	case more && !r.hidden && r.oldest.After(r.req.Until):
		r.stop("read", r.oldest, time.Time{}) // all of them are too new
	case more && !r.hidden:
		if why != "bytes" {
			why = "entries"
		}
		r.stop(why, r.oldest, time.Time{})
	case late && r.req.Source == LogSourceJournal:
		r.stop("time", last, time.Time{})
	case late && r.req.Source == LogSourceFile && r.files > 1:
		r.stop("time", r.back, time.Time{})
	case late:
		r.stop("time", first, last)
	case large:
		r.stop("read", first, time.Time{})
	default:
		r.back = first
	}
}

// stop notes why the search ended early, unless it had come back far enough.
func (r *logFinds) stop(why string, from, until time.Time) {
	if r.req.Source != LogSourceContainer && !r.ended {
		r.over = true
		r.enough()
	}
	if r.host.Stopped != "" || !from.IsZero() && from.Before(r.req.Since) && until.IsZero() {
		return
	}
	r.host.Stopped = why
	r.host.From, r.host.Until = rfc3339(from), rfc3339(until)
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

var journalLine = regexp.MustCompile(`^(\d+)\.(\d+) \S+ (.+?)(?:\[\d+\])?: `)

// endEntry takes the entry that was read, if it belongs to the answer.
func (r *logFinds) endEntry() {
	if r.entry == nil {
		return
	}
	text := strings.TrimRight(r.entry.String(), "\n")
	r.entry = nil
	e := LogEntry{at: r.at(text), Cut: r.cut != "", Source: path.Base(r.source)}
	switch r.req.Source {
	case LogSourceJournal:
		if m := journalLine.FindStringSubmatch(text); m != nil {
			e.Source = m[3]
			// The other lines are below the first one.
			text = strings.ReplaceAll(text[len(m[0]):], "\n"+strings.Repeat(" ", len(m[0])), "\n")
		}
	case LogSourceContainer:
		e.Source = r.req.Name
		_, text, _ = strings.Cut(text, " ")
	}
	masked := r.red.Masked()
	e.Text, e.Time = r.shown(text), rfc3339(e.at)
	if r.red.Level() != inventory.RedactNone && len(e.Text) > maxLogLine {
		e.Text, e.Cut = r.around(e.Text), true
	}
	// Who may not see a secret must not learn it by searching for it.
	if e.Text == "" {
		r.hidden = true
		return
	}
	if !e.at.IsZero() {
		r.oldest = e.at
		if e.at.Before(r.req.Since) || e.at.After(r.req.Until) {
			return
		}
	}
	size := len(e.Text) + logLineCost
	switch {
	case len(r.host.Entries) >= r.most:
		r.stop("entries", r.oldest, time.Time{})
	case r.bytes+size > maxLogSearchBytes:
		r.stop("bytes", r.oldest, time.Time{})
	default:
		r.host.Entries = append(r.host.Entries, e)
		r.host.masked += r.red.Masked() - masked
		r.bytes += size
		return
	}
	// Also for containers, where stop goes on with the next runtime.
	r.over = true
	r.enough()
}

// shown is an entry with its secrets masked, "" when the text is only in what is
// masked. It is masked as a whole before anything of it is left out.
func (r *logFinds) shown(entry string) string {
	lines := strings.Split(strings.ReplaceAll(entry, "\r", "\n"), "\n")
	for i, line := range lines {
		lines[i] = cleanLogText(line)
	}
	entry = r.red.Command(strings.Trim(strings.Join(lines, "\n"), "\n"))
	if r.red.Level() != inventory.RedactNone && r.cut != "" {
		entry = r.beforeCut(entry)
	}
	if r.textAt(entry) < 0 {
		return ""
	}
	return entry
}

// openPassword is one in a URL whose end is behind the cut.
var openPassword = regexp.MustCompile(`(://[^/\s:@]*:)[^/\s]*$`)

// beforeCut is what is safe to show of an entry whose rest the host left out.
func (r *logFinds) beforeCut(entry string) string {
	entry = openPassword.ReplaceAllString(entry, "${1}"+inventory.Mask)
	if strings.HasSuffix(entry, inventory.Mask) {
		return entry
	}
	return strings.ToValidUTF8(entry[:max(0, len(entry)-logSearchMargin)], "")
}

// around is the start of a long entry and what is around the text.
func (r *logFinds) around(entry string) string {
	const gap, head, before, size = " ... ", 300, 200, 7600
	from := min(r.textAt(entry), len(entry)) - before
	if from <= head {
		return strings.ToValidUTF8(entry[:size], "")
	}
	return strings.ToValidUTF8(entry[:head]+gap+entry[from:min(len(entry), from+size)], "")
}

func (r *logFinds) textAt(s string) int {
	return strings.Index(strings.ToLower(s), strings.ToLower(r.req.Text))
}

// finish says how the search of the host ended: err is that of the stream, and
// said what the host wrote to its standard error.
func (r *logFinds) finish(err error, said string) {
	h := r.host
	if strings.Contains(said, "not seeing messages from other users") {
		h.OwnOnly = true
	}
	if h.Code == "" && strings.Contains(said, "No journal files were found") {
		h.Code = "no_journal"
	}
	if h.Code != "" {
		return
	}
	if !r.over {
		r.broken(err)
	}
	if h.Stopped == "error" && h.Error == "" {
		h.Code, h.Error = string(apierror.CodeUpstream), logSearchError(cmp.Or(r.notes['R'], said))
	}
	switch {
	case h.Code != "" && len(h.Entries) == 0:
		h.Stopped, h.From = "", ""
		return
	case h.Stopped != "":
		h.State = "partial"
	default:
		h.State = "done"
	}
	slices.SortStableFunc(h.Entries, func(a, b LogEntry) int { return b.at.Compare(a.at) })
}

// broken notes that the answer of the host ended before it was complete.
func (r *logFinds) broken(err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		r.stop("time", r.oldest, time.Time{})
	case err != nil:
		r.host.Code, r.host.Error = string(KindOf(err)), err.Error()
		r.stop("error", r.oldest, time.Time{})
	case !r.ended:
		r.stop("error", r.back, time.Time{})
	}
}

// logSearchError is what a program of the host said, in one line, with
// secrets masked for everyone.
func logSearchError(said string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(said), "\n")
	line = cmp.Or(hostaudit.OneLine(cleanLogText(line)), "the host could not read all of it")
	return inventory.NewRedactor(inventory.StrictPolicy(nil), true).Command(line)
}
