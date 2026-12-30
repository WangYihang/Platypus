package operations

import (
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A search for a text in the logs of many hosts (docs/design/search-logs.md).
// The logs are read on the hosts while somebody waits, and nothing of them is
// stored.

// What a search looks through.
const (
	LogSourceJournal   = "journal"
	LogSourceFile      = "file"
	LogSourceContainer = "container"
)

const (
	maxLogSearchHosts = 100
	maxLogSearchSpan  = 7 * 24 * time.Hour
	maxLogSearchText  = 256
	// The entries of a search are shared out equally, so that a busy host does
	// not push out the others.
	maxLogSearchEntries    = 5000
	maxLogSearchOfHost     = 500
	logSearchTimeout       = 2 * time.Minute
	logSearchAtOnce        = 25
	maxLogSearchesAtServer = 4
)

// LogSearchRequest looks for a text in the logs of some hosts of a project.
type LogSearchRequest struct {
	Project string   `json:"project"`
	Agents  []string `json:"agent_ids"`
	// Selector is how the hosts were chosen, for the activity log only.
	Selector string `json:"selector,omitempty"`
	Text     string `json:"text"`
	// Source is one of LogSource…, Name a service of the journal or "", the path
	// of a file, or the name of a container.
	Source string    `json:"source"`
	Name   string    `json:"name,omitempty"`
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
	// OnHost is called for each host as it is done, one at a time.
	OnHost func(*LogSearchHost) `json:"-"`
}

func (r *LogSearchRequest) scope() Scope {
	return Scope{Project: r.Project, Agents: r.Agents, Bulk: true}
}

// LogSearchHost is what was found on a host.
type LogSearchHost struct {
	HostID   string `json:"host_id"`
	AgentID  string `json:"agent_id"`
	Hostname string `json:"hostname"`
	// State is done; partial, when Stopped says why not everything was
	// searched; or failed, when Code says why.
	State string `json:"state" enums:"done,partial,failed"`
	// Entries are the newest first; those without a time come last.
	Entries []LogEntry `json:"entries"`
	// Stopped is entries or bytes (there are more), read (the files are too
	// large), time or error.
	Stopped string `json:"stopped,omitempty" enums:"entries,bytes,read,time,error"`
	// From and Until are what was searched of a partial host, where known.
	From  string `json:"from,omitempty"`
	Until string `json:"until,omitempty"`
	// Skipped: there are files compressed in another way than gzip.
	Skipped bool `json:"skipped,omitempty"`
	// OwnOnly: the agent may not read the entries of others in the journal.
	OwnOnly bool `json:"own_only,omitempty"`
	// Code is no_journal, no_file, not_a_file, not_readable, no_container,
	// no_tool, not_reached (the search ended before its turn), host_look_only
	// (the host is set to look only and was not asked), or that of an error.
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`

	// masked is how many secrets the entries have.
	masked int
}

// LogEntry is an entry of a log, of one or more lines.
type LogEntry struct {
	// Time is by the clock of the host, RFC 3339, or "" when it has none.
	Time string `json:"time,omitempty"`
	// Source is the program, the file or the container.
	Source string `json:"source"`
	Text   string `json:"text"`
	// Cut: it was longer.
	Cut bool `json:"cut,omitempty"`

	at time.Time
}

// LogSearchEnd is what a search that ran to its end came to.
type LogSearchEnd struct {
	Hosts   int `json:"hosts"`
	Entries int `json:"entries"`
	// MaskedValues is how many secrets the inventory policy masked.
	MaskedValues int `json:"masked_values"`
}

func (s *Service) registerLogSearch() {
	s.SearchLogs = define(s, Spec{
		Name: "search_logs", Action: authz.FilesRead, Reach: ReachHost, SideEffect: Additive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryFile, Action: "logs.search", Target: TargetProject},
	}, s.searchLogs)
}

func (s *Service) searchLogs(ctx context.Context, c *Call, req *LogSearchRequest) (*LogSearchEnd, error) {
	c.describeLogSearch(req)
	if err := req.valid(); err != nil {
		return nil, err
	}
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	free, err := s.logSearches.begin(c.Caller)
	if err != nil {
		return nil, err
	}
	defer free()
	masks, err := s.logMasks(ctx, c)
	if err != nil {
		return nil, err
	}
	end := &LogSearchEnd{Hosts: len(c.Hosts)}
	var telling sync.Mutex
	err = s.searchEachHost(ctx, c, req, masks, func(h *LogSearchHost) {
		telling.Lock()
		defer telling.Unlock()
		end.Entries += len(h.Entries)
		end.MaskedValues += h.masked
		c.setMeta("entries", end.Entries)
		c.setMeta("masked_values", end.MaskedValues)
		if req.OnHost != nil {
			req.OnHost(h)
		}
	})
	if errors.Is(err, context.Canceled) {
		return nil, &Error{Kind: apierror.CodeCanceled, Msg: "the search was stopped", Err: err}
	}
	if err != nil {
		return nil, err
	}
	return end, nil
}

// logMasks are what masks the secrets of each host, one for each.
func (s *Service) logMasks(ctx context.Context, c *Call) ([]*inventory.Redactor, error) {
	reds, err := s.valueRedactors(ctx, c)
	if err != nil {
		return nil, err
	}
	masks := make([]*inventory.Redactor, len(c.Hosts))
	for i, h := range c.Hosts {
		if masks[i], err = reds.get(ctx, h); err != nil {
			return nil, err
		}
	}
	return masks, nil
}

// searchEachHost searches some hosts at a time and tells what each has. It
// ends early only when the caller leaves or loses the right.
func (s *Service) searchEachHost(ctx context.Context, c *Call, req *LogSearchRequest, masks []*inventory.Redactor, tell func(*LogSearchHost)) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	hctx, cancel := context.WithTimeout(ctx, logSearchTimeout)
	defer cancel()
	turns := make(chan struct{}, logSearchAtOnce)
	var all sync.WaitGroup
	for i, h := range c.Hosts {
		turns <- struct{}{}
		all.Go(func() {
			defer func() { <-turns }()
			// The right may have ended since the search began.
			if err := s.mayAct(ctx); err != nil {
				stop(err)
			}
			if ctx.Err() != nil {
				return
			}
			found := s.searchHostLogs(hctx, h, masks[i], req)
			// Or while the host was read.
			if err := s.mayAct(ctx); err != nil {
				stop(err)
			}
			if ctx.Err() == nil {
				tell(found)
			}
		})
	}
	all.Wait()
	return context.Cause(ctx)
}

// describeLogSearch: the text can be a secret, so only those who read complete
// commands see it in the activity log.
func (c *Call) describeLogSearch(req *LogSearchRequest) {
	setSelectorMeta(c, req.Selector)
	c.fullCommand = TruncateForAudit(req.Text, maxLogSearchText)
	c.setMeta("source", TruncateForAudit(req.Source, 32))
	if req.Name != "" {
		c.setMeta("name", TruncateForAudit(req.Name, 256))
	}
	c.setMeta("since", req.Since.UTC().Format(time.RFC3339))
	c.setMeta("until", req.Until.UTC().Format(time.RFC3339))
	c.setMeta("agents", len(c.Hosts))
	c.setMeta("hosts", firstHostNames(c.Hosts, 1000))
}

// firstHostNames are the names of hosts in about most bytes, and how many more there are.
func firstHostNames(hosts []*storage.Host, most int) string {
	var names strings.Builder
	for i, h := range hosts {
		if i > 0 && names.Len()+len(h.Hostname) > most {
			return names.String() + " and " + strconv.Itoa(len(hosts)-i) + " more hosts"
		}
		if i > 0 {
			names.WriteString(", ")
		}
		names.WriteString(TruncateForAudit(h.Hostname, 256))
	}
	return names.String()
}

var (
	unitName      = regexp.MustCompile(`^[A-Za-z0-9_.@:\\][A-Za-z0-9_.@:\\-]{0,255}$`)
	containerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,254}$`)
)

func (r *LogSearchRequest) valid() error {
	bad := func(why string, args ...any) error { return Errorf(apierror.CodeInvalidArgument, why, args...) }
	switch {
	case len(r.Agents) == 0 || len(r.Agents) > maxLogSearchHosts:
		return bad("a search is in 1 to %d hosts, not %d", maxLogSearchHosts, len(r.Agents))
	case len(slices.Compact(slices.Sorted(slices.Values(r.Agents)))) != len(r.Agents):
		return bad("agent_ids has a host twice")
	case strings.TrimSpace(r.Text) == "" || len(r.Text) > maxLogSearchText:
		return bad("text must have 1 to %d bytes", maxLogSearchText)
	case !printable(r.Text) || cleanLogText(r.Text) != r.Text:
		return bad("text must be one line without control characters")
	case r.Since.IsZero() || !r.Until.After(r.Since) || r.Until.Sub(r.Since) > maxLogSearchSpan:
		return bad("since must be before until, by at most 7 days")
	}
	return r.validName()
}

func (r *LogSearchRequest) validName() error {
	ok, want := false, ""
	switch r.Source {
	case LogSourceJournal:
		ok, want = r.Name == "" || unitName.MatchString(r.Name), "a service, such as nginx.service"
	case LogSourceFile:
		ok = path.IsAbs(r.Name) && path.Clean(r.Name) == r.Name && len(r.Name) <= 4096 && printable(r.Name)
		want = "the path of a file, such as /var/log/syslog"
	case LogSourceContainer:
		ok, want = containerName.MatchString(r.Name), "the name of a container"
	default:
		return Errorf(apierror.CodeInvalidArgument, "source must be journal, file or container")
	}
	if !ok {
		return Errorf(apierror.CodeInvalidArgument, "name must be %s", want)
	}
	return nil
}

func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// logSearches are those that run on this server. The zero value is ready to use.
type logSearches struct {
	mu sync.Mutex
	by map[string]bool
}

// begin counts a search of the caller, until free is called.
func (l *logSearches) begin(caller *Caller) (free func(), err error) {
	who := caller.UserID
	if who == "" {
		who = caller.TokenID
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by[who] {
		return nil, Errorf(apierror.CodeAlreadyRunning, "another search of yours is running: stop it, or wait for its end")
	}
	if len(l.by) >= maxLogSearchesAtServer {
		return nil, Errorf(apierror.CodeUnavailable, "%d searches are running on this server: try again in a moment", len(l.by))
	}
	if l.by == nil {
		l.by = map[string]bool{}
	}
	l.by[who] = true
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.by, who)
	}, nil
}
