package operations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Bulk runner timings.
const (
	// defaultBulkConcurrency is how many hosts a task runs at once when
	// the request does not say.
	defaultBulkConcurrency = 32
	// bulkSettleGrace is how long past a host's own time limit its
	// claim lasts, to store the answer.
	bulkSettleGrace = 30 * time.Second
	// bulkTick is how often each replica looks for lost hosts and for
	// queued ones nobody runs.
	bulkTick = 2 * time.Second
	// bulkReconnectWait is how long hosts left queued by a stopped
	// server may stay offline before they are reported so: their agents
	// need a moment to reconnect.
	bulkReconnectWait = time.Minute
	// bulkPoll is how often a waiting call looks whether another
	// replica finished its task.
	bulkPoll = 250 * time.Millisecond
	// bulkDBTimeout bounds one attempt to store something.
	bulkDBTimeout = 10 * time.Second
	// bulkNotifyEvery is how often listeners hear about a busy task.
	bulkNotifyEvery = time.Second
)

// Codes of a host in a bulk task: what State alone does not say.
const (
	bulkCodeNotSent      = storage.BulkCodeNotSent
	bulkCodeServerBusy   = "server_busy" // a reading that found no place
	bulkCodeNoReply      = "no_reply"
	bulkCodeAgentError   = "agent_error"
	bulkCodeExitNonzero  = "exit_nonzero"
	bulkCodeForbidden    = "forbidden"
	bulkCodeCancelled    = storage.BulkCodeCancelled
	bulkCodeDisconnected = "caller_disconnected"
	bulkCodeUnreadable   = "request_unreadable"
	bulkCodeHostGone     = "host_not_in_project"
	bulkCodeHostArchived = "host_archived"
	bulkCodeHostRejected = "host_rejected"
	// bulkCodeLookOnly: the agent refused it, as its host is set to look only.
	bulkCodeLookOnly = storage.BulkCodeLookOnly
)

// whyLookOnly is the error of a host that a task leaves out, being look only.
const whyLookOnly = "the host is set to look only"

// errNotNow marks a failure to prepare a task that may pass, such as an
// object store that is away: its hosts stay queued.
var errNotNow = errors.New("try again later")

// bulkKind is what the runner knows about one kind of bulk task. A
// replica runs only the kinds it knows, so a newer one can add kinds
// during a rolling upgrade.
type bulkKind struct {
	// action is what the creator needs on a host when its turn comes,
	// and what a user needs to read, cancel or retry the task.
	action authz.Action
	// hostUser is what it does when the creator's role names a user of the
	// hosts, as in Spec.
	hostUser HostUserRule
	// category is the activity category of the task's rows.
	category string
	// act, if set, is what others with a terminal on a host are told of.
	act string
	// stored: it works on what the server has and asks no agent, so an
	// archived or rejected host is as good as any.
	stored bool
	// lookOnly: a host that is set to look only takes it too. The others are
	// not sent to such a host, as its agent would refuse them.
	lookOnly bool
	// retry starts the task again on agents. Nil: it is not to be repeated as
	// it was, as the host may have changed since.
	retry func(s *Service, ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error)
	// retryKnown is set if it can only go on from a known end, and only once: the
	// next retry goes on from the first.
	retryKnown bool
	// cancel stops what runs, for the user by; without it, that goes on to its
	// end.
	cancel func(s *Service, ctx context.Context, t *storage.BulkTask, by string) error
	// prepare turns a stored task into the work to do on each host. An
	// error other than errNotNow says that it never will. Nil for a followed
	// task: other code does the work. Its operation has the row in the activity
	// log, so there is no category; so it is for readings, which can be both.
	prepare func(ctx context.Context, t *storage.BulkTask, secrets string) (*bulkWork, error)
}

// bulkWork runs one task on one host at a time.
type bulkWork struct {
	// order, if set, returns which of the queued agents may run now, in
	// groups: those of the first take the free places first.
	order func(ctx context.Context, t *storage.BulkTask, queued []string) [][]string
	// timeout bounds run.
	timeout time.Duration
	// run does the work on h. It is called at most once per host and
	// task, and must report BulkUnknown when it cannot tell whether the
	// agent acted. progress stores how far it got, as the host's result
	// so far. as is as whom to call the agent.
	run func(ctx context.Context, h *storage.Host, as authz.HostUser, progress func(result string)) bulkOutcome
}

// bulkOutcome is what became of one host (storage.BulkTaskHost).
type bulkOutcome struct {
	state, code, err string
	result           string
}

// BulkTasks runs stored bulk tasks. Set the exported fields before the first
// task; Run goes on with what a stopped server left.
//
// Nothing is sent to a host before its claim (storage.BulkTasksRepo.Claim) is
// committed, and a claimed host is never claimable again: an operation reaches
// a host at most once, wherever it stops.
type BulkTasks struct {
	db    *storage.DB
	links *core.AgentLinkService
	authz *authz.Authorizer
	kinds map[string]bulkKind

	// Runner names this server process ("replica id/boot id"). It must
	// change at every start: that is how the hosts of the previous
	// process are recognised as lost.
	Runner string
	// LiveSince is the oldest heartbeat of a live replica. Nil: this
	// server runs alone.
	LiveSince func() time.Time
	// Drain stops new claims when the server drains, and is held open
	// for hosts that are running. Nil never drains.
	Drain *drain.State
	// Notify tells listeners that a task changed, at most once per
	// bulkNotifyEvery and task. Nil tells nobody.
	Notify func(projectID, taskID, kind string)
	// HostActs is Deps.HostActs.
	HostActs func(HostAct)
	// Builds keeps the plugin builds of tasks, and the files to send. Nil
	// keeps none: a plugin task runs in the process that accepted it only.
	Builds objstore.Store
	// ListedKey is the publisher key the marketplace index lists for a
	// plugin version now, nil when it lists none. Without it the key
	// listed when the task was accepted counts.
	ListedKey func(ctx context.Context, pluginID, version string) []byte
	// SystemKey is the publisher key file of the server's system bundle:
	// it signs plugins under the built-in ids as the system key does
	// (pluginbundle.MaySignID). Nil: the system key alone.
	SystemKey []byte
	// Jobs runs the scans and audits that tasks follow.
	Jobs ResumableRunner
	// Upgrades runs the agent upgrades.
	Upgrades *AgentUpgrades

	// updatePoll is how often a host is asked how far its package update is.
	updatePoll time.Duration
	// updateBack is how long a host may take to come back from a restart.
	updateBack time.Duration
	// packages collects the packages of a host again and says whether it
	// needs a restart.
	packages func(ctx context.Context, h *storage.Host) string
	// compared reads the packages of a host again and compares them with known
	// vulnerabilities.
	compared func(ctx context.Context, h *storage.Host) error
	// sshKeysNow collects the SSH keys of a host again and returns the files
	// that have one of the fingerprints; false when it could not.
	sshKeysNow func(ctx context.Context, h *storage.Host, fingerprints []string) ([]SSHKeyFile, bool)
	// hosts holds what pushing a plugin to a host needs.
	hosts *Service
	// accepted holds the builds of tasks just created here, by task id,
	// until the task's first run takes them.
	accepted sync.Map
	// installs is how many hosts a plugin task runs on at once; tests change it.
	installs int

	reads waitingReads

	mu sync.Mutex
	// pumps are the tasks being run here; the channel closes when the
	// pump ends.
	pumps map[string]chan struct{}
	// notices are the tasks Notify was called for in the last
	// bulkNotifyEvery; true once they changed again since.
	notices map[string]bool
	// arriving is how many bytes are being kept now, by project.
	arriving map[string]int64
	// probe, in tests, is called at each point the server could stop
	// at; an error at bulkPointClaimed is a commit in doubt.
	probe func(point string) error
	// stopLook and recheck are how often a long work looks whether it was
	// cancelled, and whether who started it still may.
	stopLook, recheck time.Duration
}

// Points BulkTasks.probe is called at.
const (
	bulkPointClaim   = "claim"   // before a claim
	bulkPointClaimed = "claimed" // a claim committed, nothing sent
	bulkPointSend    = "send"    // about to send
	bulkPointStore   = "store"   // answered, about to store the outcome
)

// NewBulkTasks builds the runner of one server process. dist has the
// agent build that upgrades compare with; see NewAgentUpgrades.
func NewBulkTasks(db *storage.DB, links *core.AgentLinkService, dist *core.Distributor) *BulkTasks {
	b := &BulkTasks{
		db: db, links: links, authz: authz.New(db), Runner: "local/" + uuid.NewString(),
		Upgrades: NewAgentUpgrades(db, links, dist), hosts: &Service{db: db, links: links, authz: authz.New(db), now: time.Now},
		pumps: map[string]chan struct{}{}, notices: map[string]bool{}, arriving: map[string]int64{}, updatePoll: 3 * time.Second, updateBack: 10 * time.Minute,
		probe: func(string) error { return nil }, installs: BulkInstallConcurrency,
		stopLook: time.Second, recheck: 15 * time.Second, reads: waitingReads{away: map[string]time.Time{}},
	}
	b.hosts.bulk = b
	b.hosts.chain = b.hosts.defaultChain()
	b.hosts.reporting.places = newPlaces(maxHostReports, "reports")
	b.hosts.reading, b.hosts.acting = newDetached(maxDetached, maxDetachedReads)
	b.hosts.registerInventory()
	b.hosts.registerReadAgain()
	b.packages, b.compared, b.sshKeysNow = b.collectPackages, b.compareNow, b.collectSSHKeys
	b.kinds = map[string]bulkKind{
		bulkKindExec:           execBulkKind(links),
		bulkKindConnect:        connectBulkKind(links),
		bulkKindAgentUpgrade:   b.Upgrades.bulkKind(),
		bulkKindPluginInstall:  b.pluginKind(false),
		bulkKindPluginUpgrade:  b.pluginKind(true),
		bulkKindPackageCheck:   b.packageKind(false),
		bulkKindPackageInstall: b.packageKind(true),
		bulkKindSSHKeyAdd:      b.sshKeyKind(),
		bulkKindSSHKeyRemove:   b.sshKeyKind(),
		bulkKindSSHKeyRestore:  b.sshKeyKind(),
		bulkKindFileSend:       b.fileKind(),
		bulkKindFileRestore:    b.fileKind(),
		bulkKindFileDelete:     b.removeKind(bulkKindFileDelete),
		bulkKindFileTrash:      b.removeKind(bulkKindFileTrash),
		bulkKindHostReport:     b.reportKind(),

		taskKindSecurityScan:    scanTaskKind(),
		taskKindConfigAudit:     scanTaskKind(),
		taskKindInventoryRead:   b.readKind(),
		taskKindServiceAction:   {action: authz.HostsExec},
		taskKindContainerAction: {action: authz.HostsExec},
	}
	for name, retry := range map[string]func(*Service, context.Context, *Caller, *storage.BulkTask, []string) (*BulkTaskView, error){
		bulkKindExec: (*Service).retryBulkExec, bulkKindConnect: (*Service).retryBulkConnect, bulkKindAgentUpgrade: (*Service).retryUpgradeBatch,
		bulkKindPackageCheck: (*Service).retryPackageTask, bulkKindPackageInstall: (*Service).retryPackageTask,
		bulkKindSSHKeyAdd: (*Service).retrySSHKeyTask, bulkKindSSHKeyRemove: (*Service).retrySSHKeyTask, bulkKindSSHKeyRestore: (*Service).retrySSHKeyTask,
		bulkKindFileSend: (*Service).retryFileTask, bulkKindFileRestore: (*Service).retryFileTask,
		bulkKindFileDelete: (*Service).retryRemoval, bulkKindFileTrash: (*Service).retryRemoval, bulkKindHostReport: (*Service).retryHostReport,
		bulkKindPluginInstall: (*Service).retryPluginAsBefore, bulkKindPluginUpgrade: (*Service).retryPluginAsBefore,
	} {
		kind := b.kinds[name]
		kind.retry = retry
		b.kinds[name] = kind
	}
	return b
}

// create stores t and its hosts.
func (b *BulkTasks) create(ctx context.Context, t *storage.BulkTask, secrets string, hosts []*storage.BulkTaskHost) error {
	err := b.db.BulkTasks().Create(ctx, t, secrets, hosts)
	if err == nil {
		b.after(ctx, t, t.FinishedAt != 0)
		return nil
	}
	if errors.Is(err, storage.ErrBulkTaskExists) {
		return err // The other task goes on.
	}
	// The commit may have gone through all the same. The caller is told
	// it failed, so nothing of it should run.
	_, _ = b.closeQueued(ctx, storage.AllHosts(), t, storage.BulkCancelled, bulkCodeNotSent, "the task could not be stored", "")
	return err
}

// changed tells listeners that t changed: at once, then at most once
// per bulkNotifyEvery, the last change included.
func (b *BulkTasks) changed(t *storage.BulkTask) {
	if b.Notify == nil {
		return
	}
	b.mu.Lock()
	_, recent := b.notices[t.ID]
	b.notices[t.ID] = recent
	b.mu.Unlock()
	if !recent {
		b.notify(t.ProjectID, t.ID, t.Kind)
	}
}

func (b *BulkTasks) notify(projectID, id, kind string) {
	b.Notify(projectID, id, kind)
	time.AfterFunc(bulkNotifyEvery, func() {
		b.mu.Lock()
		again := b.notices[id]
		if again {
			b.notices[id] = false
		} else {
			delete(b.notices, id)
		}
		b.mu.Unlock()
		if again {
			b.notify(projectID, id, kind)
		}
	})
}

// start runs task id's queued hosts here, unless that already happens,
// and returns a channel that closes when no host of it runs here any
// more. A host whose agent is offline is reported so, or with
// onlineOnly left alone. Cancelling ctx does not stop hosts.
func (b *BulkTasks) start(ctx context.Context, id string, onlineOnly func(agentID string) bool) <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if done, ok := b.pumps[id]; ok {
		return done
	}
	done := make(chan struct{})
	b.pumps[id] = done
	// Before the request that started it ends, so a drain waits for it.
	tracked := b.Drain.Track()
	go func() {
		defer func() {
			tracked()
			b.mu.Lock()
			delete(b.pumps, id)
			b.mu.Unlock()
			close(done)
		}()
		// It outlives the call, and asks for each host itself (admit).
		b.pump(storage.WithWriteCheck(context.WithoutCancel(ctx), nil), id, onlineOnly)
	}()
	return done
}

func (b *BulkTasks) runsHere(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.pumps[id]
	return ok
}

// pump claims and runs task id's queued hosts, as many at a time as the
// task allows, until it can claim no more and those it claimed ended.
func (b *BulkTasks) pump(ctx context.Context, id string, online func(string) bool) {
	t, work, err := b.load(ctx, id)
	if err != nil {
		log.L.WarnContext(ctx, "bulk_task.load_failed", "task_id", id, "error", err.Error())
		return
	}
	ended := make(chan struct{}, defaultBulkConcurrency)
	running := 0
	for {
		n := b.claimAndRun(ctx, t, work, online, ended)
		if running += n; running == 0 {
			return
		}
		<-ended
		running--
		// Those that ended meanwhile free their slots in one claim.
		for len(ended) > 0 {
			<-ended
			running--
		}
	}
}

// claimAndRun claims as many hosts as t may run now and runs each in the
// background, reporting on ended. It returns how many.
func (b *BulkTasks) claimAndRun(ctx context.Context, t *storage.BulkTask, work *bulkWork, online func(string) bool, ended chan<- struct{}) int {
	hosts, err := b.claim(ctx, t, work, online)
	if err != nil {
		log.L.WarnContext(ctx, "bulk_task.claim_failed", "task_id", t.ID, "error", err.Error())
	}
	for _, h := range hosts {
		go func() {
			defer func() { ended <- struct{}{} }()
			b.runHost(ctx, t, work, h)
		}()
	}
	if len(hosts) > 0 {
		b.changed(t)
	}
	return len(hosts)
}

// load reads task id and prepares its work. A request this server
// cannot read ends the task's queued hosts as failed.
func (b *BulkTasks) load(ctx context.Context, id string) (*storage.BulkTask, *bulkWork, error) {
	t, err := b.db.BulkTasks().Get(ctx, storage.AllHosts(), id)
	if t == nil {
		return nil, nil, err
	}
	kind, ok := b.kinds[t.Kind]
	if !ok || kind.prepare == nil {
		return nil, nil, fmt.Errorf("unknown kind %q", t.Kind)
	}
	var (
		secrets string
		work    *bulkWork
	)
	if err == nil {
		secrets, err = b.db.BulkTasks().Secrets(ctx, id)
	}
	if err != nil && !errors.Is(err, storage.ErrBulkTaskSealed) {
		return nil, nil, err
	}
	if err == nil {
		work, err = kind.prepare(ctx, t, secrets)
	}
	if errors.Is(err, errNotNow) {
		return nil, nil, err
	}
	if err != nil {
		_, _ = b.closeQueued(ctx, storage.AllHosts(), t, storage.BulkFailed, bulkCodeUnreadable, "the stored request cannot be read; nothing was sent", "")
		return nil, nil, err
	}
	return t, work, nil
}

// claim takes as many queued hosts as t may run now. Nothing may be
// sent to a host unless claim returned it.
func (b *BulkTasks) claim(ctx context.Context, t *storage.BulkTask, work *bulkWork, online func(string) bool) ([]*storage.BulkTaskHost, error) {
	if b.Drain.Draining() {
		return nil, nil
	}
	if err := b.probe(bulkPointClaim); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, bulkDBTimeout)
	defer cancel()
	agents, err := b.db.BulkTasks().QueuedAgents(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	if online != nil {
		agents = slices.DeleteFunc(agents, func(id string) bool { return !online(id) })
	}
	if len(agents) == 0 {
		return nil, nil
	}
	groups := [][]string{agents}
	if work.order != nil {
		groups = work.order(ctx, t, agents)
	}
	now := time.Now()
	var hosts []*storage.BulkTaskHost
	for _, group := range groups {
		var more []*storage.BulkTaskHost
		if more, err = b.db.BulkTasks().Claim(ctx, t.ID, b.Runner, group, now, now.Add(work.timeout+bulkSettleGrace)); err != nil {
			break
		}
		hosts = append(hosts, more...)
	}
	if len(hosts) > 0 {
		err = nil // those are claimed; the others stay queued
	}
	if err == nil {
		err = b.probe(bulkPointClaimed)
	}
	if err != nil {
		// In doubt: the claim may be stored, but nothing was sent, and
		// nothing will be.
		return nil, err
	}
	return hosts, nil
}

// runHost does t's work on a claimed host and stores what became of it.
func (b *BulkTasks) runHost(ctx context.Context, t *storage.BulkTask, work *bulkWork, h *storage.BulkTaskHost) {
	// Whether it was sent is not known if the work ends in a panic.
	out := bulkOutcome{state: storage.BulkUnknown, code: bulkCodeNoReply}
	if err := log.Guard("a bulk task's host", func() error {
		out = b.execute(ctx, t, work, h)
		return nil
	}); err != nil {
		out.err = err.Error()
	}
	h.State, h.Code, h.Error, h.Result = out.state, out.code, out.err, out.result
	b.settle(ctx, t, h)
}

// execute admits the host and runs the work on it.
func (b *BulkTasks) execute(ctx context.Context, t *storage.BulkTask, work *bulkWork, h *storage.BulkTaskHost) bulkOutcome {
	// A third of the grace is kept for storing the outcome.
	ctx, cancel := context.WithDeadline(ctx, time.UnixMilli(h.DeadlineAt).Add(-bulkSettleGrace/3))
	defer cancel()
	host, as, refused := b.admit(ctx, t, h)
	if refused != nil {
		return *refused
	}
	if ctx.Err() != nil || b.probe(bulkPointSend) != nil {
		return notSent("the server was too slow to send it")
	}
	var told toldWorkers
	if act := b.kinds[t.Kind].act; act != "" {
		told = b.tellWorkers(ctx, t, act, host)
	}
	ctx, cancelRun := context.WithTimeout(ctx, work.timeout)
	defer cancelRun()
	out := work.run(ctx, host, as, func(result string) {
		if err := b.db.BulkTasks().SaveProgress(ctx, h, result); err != nil {
			log.L.WarnContext(ctx, "bulk_task.progress_failed", "task_id", t.ID, "agent_id", h.AgentID, "error", err.Error())
			return
		}
		b.changed(t)
	})
	told.ended(host.ID, endOfTask(out.state))
	return out.refusedByLookOnly()
}

// refusedByLookOnly gives the refusal of a look-only host its code. Nothing was
// done there, also where a broken stream reads as not known.
func (o bulkOutcome) refusedByLookOnly() bulkOutcome {
	if o.state != storage.BulkSucceeded && refusedAsLookOnly(o.err) {
		o.state, o.code = storage.BulkFailed, bulkCodeLookOnly
	}
	return o
}

// refusedAsLookOnly reports whether err is an agent's refusal on a look-only
// host. The agent puts the code before its sentence.
func refusedAsLookOnly(err string) bool { return strings.Contains(err, bulkCodeLookOnly+":") }

func notSent(why string) bulkOutcome {
	return bulkOutcome{state: storage.BulkFailed, code: bulkCodeNotSent, err: "not sent: " + why}
}

func bulkCancelled(code, why string) *bulkOutcome {
	return &bulkOutcome{state: storage.BulkCancelled, code: code, err: why}
}

// admit checks, just before h's turn, what may have changed since the
// task was created: that its creator may still do this in the project, as the
// same user of the hosts, and that the host is still there. A creator who may
// not is refused for every host left.
func (b *BulkTasks) admit(ctx context.Context, t *storage.BulkTask, h *storage.BulkTaskHost) (*storage.Host, authz.HostUser, *bulkOutcome) {
	may, err := b.creatorAs(ctx, t)
	as := may.As
	if err != nil {
		var no *authz.Denied
		if !errors.As(err, &no) {
			log.L.WarnContext(ctx, "bulk_task.authorize_failed", "task_id", t.ID, "agent_id", h.AgentID, "error", err.Error())
			out := notSent("the creator's permission could not be checked")
			return nil, as, &out
		}
		why := "the user who started this may no longer do it: " + no.Msg
		_, _ = b.closeQueued(ctx, storage.AllHosts(), t, storage.BulkCancelled, bulkCodeForbidden, why, "")
		return nil, as, bulkCancelled(bulkCodeForbidden, why)
	}
	host, refused := b.hostNow(ctx, t, h, may.Hosts)
	return host, as, refused
}

// creatorAs asks whether t's creator may still do it, as whom, and on which
// hosts.
func (b *BulkTasks) creatorAs(ctx context.Context, t *storage.BulkTask) (authz.Access, error) {
	kind := b.kinds[t.Kind]
	caller, err := storedCaller(ctx, b.db, t.CreatedBy, t.TokenID, OriginREST)
	if err != nil {
		return authz.Access{}, err
	}
	if err := b.authz.CheckScope(&caller.Principal, kind.action); err != nil {
		return authz.Access{}, err
	}
	may, err := b.authz.Authorize(ctx, &caller.Principal, kind.action, authz.Resource{ProjectID: t.ProjectID})
	switch now := kind.hostUser.on(may.As); {
	case err != nil:
		return authz.Access{}, err
	case now.Name() != "" && kind.hostUser != HostUserRuns:
		return authz.Access{}, authz.NotAsHostUser(now)
	case now.Name() != t.HostUser:
		return authz.Access{}, authz.OtherHostUser(now)
	default:
		may.As = now
		return may, nil
	}
}

// hostNow is h's host as it is now, if t may still go there: a host that the
// creator does not reach now is as one that is gone.
func (b *BulkTasks) hostNow(ctx context.Context, t *storage.BulkTask, h *storage.BulkTaskHost, reach storage.HostReach) (*storage.Host, *bulkOutcome) {
	host, err := b.db.Hosts().GetByID(ctx, h.HostID)
	var reached map[string]bool
	if err == nil {
		reached, err = b.db.Hosts().Reached(ctx, reach, h.HostID)
	}
	switch {
	case err != nil && !errors.Is(err, storage.ErrNotFound):
		log.L.WarnContext(ctx, "bulk_task.host_failed", "task_id", t.ID, "agent_id", h.AgentID, "error", err.Error())
		out := notSent("the host could not be looked up")
		return nil, &out
	case err != nil || !reached[h.HostID] || host.ProjectID != t.ProjectID || host.AgentID != h.AgentID:
		return nil, bulkCancelled(bulkCodeHostGone, fmt.Sprintf("agent %s not in project %s", h.AgentID, t.ProjectID))
	case b.kinds[t.Kind].stored:
	case host.ArchivedAt != nil:
		return nil, bulkCancelled(bulkCodeHostArchived, "the host is archived")
	case host.ApprovalStatus == storage.HostApprovalRejected:
		return nil, bulkCancelled(bulkCodeHostRejected, "the host is rejected")
	case !b.kinds[t.Kind].lookOnly && lookOnly(host.AgentSupport):
		return nil, bulkCancelled(bulkCodeLookOnly, whyLookOnly)
	}
	return host, nil
}

// settle stores what became of h, trying again until its claim runs
// out; then the host is given up as unknown (SettleLost).
func (b *BulkTasks) settle(ctx context.Context, t *storage.BulkTask, h *storage.BulkTaskHost) {
	for wait := bulkPoll; ; wait = min(2*wait, 5*time.Second) {
		err := b.probe(bulkPointStore)
		var finished bool
		if err == nil {
			dbctx, cancel := context.WithTimeout(ctx, bulkDBTimeout)
			_, finished, err = b.db.BulkTasks().Settle(dbctx, h, time.Now())
			cancel()
		}
		if err == nil {
			b.after(ctx, t, finished)
			return
		}
		log.L.WarnContext(ctx, "bulk_task.settle_failed", "task_id", h.TaskID, "agent_id", h.AgentID, "state", h.State, "error", err.Error())
		if time.Now().Add(wait).UnixMilli() > h.DeadlineAt {
			return
		}
		time.Sleep(wait)
	}
}

// closeQueued ends t's queued hosts in reach without running them.
func (b *BulkTasks) closeQueued(ctx context.Context, reach storage.HostReach, t *storage.BulkTask, state, code, why, by string) (int, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bulkDBTimeout)
	defer cancel()
	n, finished, err := b.db.BulkTasks().CloseQueued(ctx, reach, t.ID, state, code, why, by, time.Now())
	if err != nil {
		log.L.WarnContext(ctx, "bulk_task.close_failed", "task_id", t.ID, "error", err.Error())
		return 0, err
	}
	if n > 0 {
		b.after(ctx, t, finished)
	}
	return n, nil
}

// after follows a stored change of t: listeners are told, and the one
// change that ended the task writes its activity row.
func (b *BulkTasks) after(ctx context.Context, t *storage.BulkTask, finished bool) {
	// What is followed has a row of its own: that of the operation.
	if finished && b.kinds[t.Kind].category != "" {
		if full, err := b.db.BulkTasks().Get(ctx, storage.AllHosts(), t.ID); full != nil {
			activity.Record(b.endRow(full))
		} else {
			log.L.WarnContext(ctx, "bulk_task.end_audit_failed", "task_id", t.ID, "error", err.Error())
		}
	}
	b.changed(t)
}

// endRow is the activity row of a task that ended: its counts, for its
// creator. What it ran and answered stays in the task.
func (b *BulkTasks) endRow(t *storage.BulkTask) activity.Input {
	dur := t.FinishedAt - t.CreatedAt
	in := activity.Input{
		Category: b.kinds[t.Kind].category, Action: "bulk_task.end",
		ProjectID: &t.ProjectID, TargetType: "bulk_task", TargetID: t.ID,
		Outcome: storage.OutcomeSuccess, DurationMs: &dur, At: time.UnixMilli(t.FinishedAt).UTC(),
	}
	setActor(&in, taskCreator(t))
	meta := map[string]any{"kind": t.Kind, "agents": t.Hosts()}
	for state, n := range t.Counts {
		meta[state] = n
	}
	if t.Counts[storage.BulkSucceeded] == 0 && t.Hosts() > 0 {
		in.Outcome = storage.OutcomeError
	}
	in.Meta = meta
	return in
}

// taskCreator is who created t, for activity rows: it says nothing of
// what they may do now (storedCaller does).
func taskCreator(t *storage.BulkTask) *Caller {
	return &Caller{UserID: t.CreatedBy, TokenID: t.TokenID, Token: t.TokenID != ""}
}

// wait returns once task id ended, on whichever replica, or ctx is
// done.
func (b *BulkTasks) wait(ctx context.Context, id string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.start(ctx, id, nil):
		}
		t, err := b.db.BulkTasks().Get(ctx, storage.AllHosts(), id)
		if err == nil && t.FinishedAt != 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(bulkPoll):
		}
	}
}

// Run settles hosts whose server stopped and runs the queued ones
// nobody runs, until ctx ends. Every replica does this; the database
// decides who gets a host.
func (b *BulkTasks) Run(ctx context.Context) {
	tick := time.NewTicker(bulkTick)
	defer tick.Stop()
	waiting := map[string]time.Time{}
	for {
		b.sweep(ctx)
		b.tendReads(ctx)
		waiting = b.adopt(ctx, waiting)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sweep settles the hosts of stopped servers and passed deadlines.
func (b *BulkTasks) sweep(ctx context.Context) {
	var liveSince time.Time
	if b.LiveSince != nil {
		liveSince = b.LiveSince()
	}
	lost, err := b.db.BulkTasks().SettleLost(ctx, b.Runner, liveSince, time.Now())
	if err != nil {
		if ctx.Err() == nil {
			log.L.WarnContext(ctx, "bulk_task.sweep_failed", "error", err.Error())
		}
		return
	}
	ended, err := b.db.BulkTasks().FollowEndedJobs(ctx)
	if err != nil && ctx.Err() == nil {
		log.L.WarnContext(ctx, "bulk_task.jobs_failed", "error", err.Error())
	}
	for _, id := range ended {
		if lost == nil {
			lost = map[string]bool{}
		}
		lost[id] = true
	}
	for id, finished := range lost {
		if t, err := b.db.BulkTasks().Get(ctx, storage.AllHosts(), id); t != nil {
			b.after(ctx, t, finished)
		} else {
			log.L.WarnContext(ctx, "bulk_task.sweep_failed", "task_id", id, "error", err.Error())
		}
	}
}

// online reports whether agentID has a link, to any replica.
func (b *BulkTasks) online(agentID string) bool {
	_, ok := b.links.Get(agentID)
	return ok
}

// adopt runs the queued hosts nobody runs. waiting holds since when a
// task has had only offline agents queued; past bulkReconnectWait they
// run anyway, which reports them offline. It returns the new waiting.
func (b *BulkTasks) adopt(ctx context.Context, waiting map[string]time.Time) map[string]time.Time {
	still := map[string]time.Time{}
	if b.Drain.Draining() {
		return still
	}
	kinds := make([]string, 0, len(b.kinds))
	for k, kind := range b.kinds {
		if kind.prepare == nil || k == taskKindInventoryRead { // tendReads
			continue
		}
		kinds = append(kinds, k)
	}
	ids, err := b.db.BulkTasks().Claimable(ctx, kinds)
	if err != nil {
		if ctx.Err() == nil {
			log.L.WarnContext(ctx, "bulk_task.adopt_failed", "error", err.Error())
		}
		return waiting
	}
	for _, id := range ids {
		if b.runsHere(id) {
			continue
		}
		agents, err := b.db.BulkTasks().QueuedAgents(ctx, id)
		if err != nil {
			continue
		}
		since, ok := waiting[id]
		switch {
		case slices.ContainsFunc(agents, b.online):
			b.start(ctx, id, b.online)
		case !ok:
			still[id] = time.Now()
		case time.Since(since) < bulkReconnectWait:
			still[id] = since
		default:
			b.start(ctx, id, nil)
		}
	}
	return still
}
