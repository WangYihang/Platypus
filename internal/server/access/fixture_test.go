package access

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/server"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// accountPassword is the one of every account of an accessServer.
const accountPassword = storagetest.Password

// accessServer is the REST engine as the server builds it, every route and MCP
// tool included, over a database with two projects of one host each.
// Nothing runs in the background and no agent is connected.
type accessServer struct {
	db     *storage.DB
	engine *gin.Engine
	links  *core.AgentLinkService
	dir    string
	root   *user.User
	// here is the project the callers of a test have a role in; there is
	// the other one. Both hold one object of each kind.
	here, there *accessProject
}

// accessProject is a project and the objects in it.
type accessProject struct {
	id   string
	host *storage.Host
	// mark is in the ids and names of its objects.
	mark string
	// objects are the ids of its objects, by the part of the route that
	// names them: "alerts/:id".
	objects map[string]string
}

func newAccessServer(t *testing.T) *accessServer {
	t.Helper()
	return newAccessServerWith(t, "here")
}

// newAccessServerWith calls the project here by this name. The recorder of
// activity is one for the process: what a test before still writes, such as the
// end of a WebSocket, is stored by the server of the next, and shows there in a
// project of the same name.
func newAccessServerWith(t *testing.T, here string) *accessServer {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	return newAccessServerNamed(t, storagetest.OpenDB(t), dir, &config.Options{}, here)
}

func newAccessServerOn(t *testing.T, db *storage.DB, dir string, cfg *config.Options) *accessServer {
	t.Helper()
	return newAccessServerNamed(t, db, dir, cfg, "here")
}

func newAccessServerNamed(t *testing.T, db *storage.DB, dir string, cfg *config.Options, here string) *accessServer {
	t.Helper()
	ctx := t.Context()
	system, err := storage.EnsureSystemUser(ctx, db)
	must(t, err)
	_, err = storage.EnsureDefaultProject(ctx, db, system)
	must(t, err)

	s := &accessServer{db: db, root: &user.User{ID: "u-root", Username: "root", Role: user.RoleAdmin, PasswordHash: storagetest.PasswordHash(), CreatedAt: time.Now().UTC()}}
	must(t, db.Users().Create(ctx, s.root))
	s.here, s.there = s.newProject(t, here), s.newProject(t, "there")

	s.run(t, dir, cfg)
	certs := pki.New(db)
	s.addObjects(t, certs, s.here)
	s.addObjects(t, certs, s.there)
	return s
}

// run builds the engine over s.db with cfg, which may make it a replica.
func (s *accessServer) run(t *testing.T, dir string, cfg *config.Options) {
	t.Helper()
	ctx, db := t.Context(), s.db
	cfg.DataDir, cfg.MCPEnabled, cfg.MCPAllowExec, cfg.MCPAllowActions, cfg.ObjectsPresignTTL = dir, true, true, true, time.Minute
	objects, err := objstore.NewLocal(filepath.Join(dir, "objects"))
	must(t, err)
	certs := pki.New(db)
	cl := server.NewCluster(cfg, db)
	cl.StartBus(ctx)
	engine, links, recordings := server.NewEngine(ctx, cfg, db, certs, settings.New(db, cfg), linkkey.New(db), objects, cl, backup.NewIncoming(cfg), &checks.List{})
	t.Cleanup(func() { recordings.Wait(context.Background()) }) // it writes to dir, which goes after this
	t.Cleanup(func() {
		rec := activity.GetRecorder()
		activity.SetRecorder(nil)
		rec.Close() // it writes to the database, which closes after this
	})
	_, _, err = server.SetupObservability(ctx, cfg, db, engine, links, objects)
	must(t, err)
	s.engine, s.links, s.dir = engine, links, dir
	if cfg.Cluster {
		cl.Start(ctx, engine)
		t.Cleanup(func() { cl.Close(context.Background()) })
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (s *accessServer) newProject(t *testing.T, slug string) *accessProject {
	t.Helper()
	ctx := t.Context()
	p := &storage.Project{ID: "p-" + slug, Slug: slug, Name: slug, CreatedBy: s.root.ID, CreatedAt: time.Now().UTC()}
	must(t, s.db.Projects().Create(ctx, p))
	h, err := s.db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: p.ID, MachineID: "m-" + slug, Hostname: "host-" + slug, OS: "linux", AgentID: "agent-" + slug, SeenAt: time.Now().UTC(),
	})
	must(t, err)
	return &accessProject{id: p.ID, host: h, mark: p.ID, objects: map[string]string{}}
}

// addObjects gives p one object of each kind that a route can name.
func (s *accessServer) addObjects(t *testing.T, certs *pki.Service, p *accessProject) {
	t.Helper()
	ctx, now := t.Context(), time.Now().UTC()
	agent, ms, future := p.host.AgentID, now.UnixMilli(), now.Add(time.Hour)
	o := p.objects
	own, people := "own ", p.mark
	if p.mark != p.id { // the second host of a project, which its people are not about
		own, people = p.mark+"-", "second"
	}
	id := func(route string) string {
		o[route] = strings.ReplaceAll(strings.Split(route, "/")[0], "_", "-") + "-of-" + p.mark
		return o[route]
	}
	o["agents/:agent_id"], o["hosts/:hid"], o["machines/:hid"] = agent, p.host.ID, p.host.ID
	o["plugins/:plugin_id"] = "org.example.plugin"

	member := &user.User{ID: "members-of-" + people, Username: "member-" + people, Role: user.RoleViewer, PasswordHash: storagetest.PasswordHash(), CreatedAt: now}
	o["members/:uid"] = member.ID
	must(t, s.db.Users().Create(ctx, member))
	must(t, s.db.Projects().AddMember(ctx, p.id, member.ID, user.RoleViewer))

	must(t, s.db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID: id("recordings/:id"), ProjectID: p.id, HostID: p.host.ID, AgentID: agent, UserID: s.root.ID, Title: "secret title " + p.mark,
		Status: storage.RecordingStatusCompleted, StartedAt: now,
	}))
	must(t, s.db.FileTransfers().Create(ctx, &storage.FileTransfer{
		ID: id("transfers/:id"), ProjectID: p.id, HostID: p.host.ID, UserID: s.root.ID, Direction: "download", Kind: "file",
		PathsJSON: "[]", Status: storage.TransferStatusRunning, StartedAt: now,
	}))
	must(t, s.db.FileUploads().Create(ctx, &storage.FileTransfer{
		ID: id("uploads/:id"), ProjectID: p.id, HostID: p.host.ID, UserID: s.root.ID, Direction: "upload", Kind: "file",
		PathsJSON: "[]", Status: storage.TransferStatusRunning, StartedAt: now,
	}, &storage.FileUpload{FileName: "f", PartSize: 1, Keep: time.Hour}, 9, now))
	must(t, s.db.ResumableJobs().Create(ctx, &storage.ResumableJob{
		ID: id("resumable-jobs/:jid"), ProjectID: p.id, HostID: p.host.ID, AgentID: agent, PluginID: "org.example.plugin", Method: "scan",
		RequestJSON: "{}", State: storage.ResumableStateWaiting, CreatedBy: s.root.ID, CreatedAt: ms, UpdatedAt: ms,
	}))
	must(t, s.db.ResumableJobs().CreateSchedule(ctx, &storage.ResumableJobSchedule{
		ID: id("resumable-job-schedules/:sid"), ProjectID: p.id, AgentID: agent, PluginID: "org.example.plugin", Method: "scan",
		RequestJSON: "{}", Every: "daily", Enabled: true, NextRunAt: future.UnixMilli(), CreatedBy: s.root.ID, CreatedAt: ms,
	}))
	task := &storage.BulkTask{ID: id("bulk_tasks/:id"), ProjectID: p.id, Kind: "exec", Title: "id", Request: `{"command":"id"}`, MaxConcurrency: 1, CreatedBy: s.root.ID, CreatedAt: ms}
	must(t, s.db.BulkTasks().Create(ctx, task, "", []*storage.BulkTaskHost{{HostID: p.host.ID, AgentID: agent, Hostname: p.host.Hostname, State: storage.BulkQueued}}))
	o["hosts/:seq"] = "0"
	upgrade := *task
	upgrade.ID, upgrade.Kind, upgrade.Request = id("agent_upgrades/:batch_id"), "agent_upgrade", "{}"
	must(t, s.db.BulkTasks().Create(ctx, &upgrade, "", []*storage.BulkTaskHost{{HostID: p.host.ID, AgentID: agent, Hostname: p.host.Hostname, State: storage.BulkQueued}}))

	// The client refuses this address, so a test message goes nowhere.
	channel := &storage.AlertChannel{ProjectID: p.id, Name: own + "channel", Kind: "json", Target: "127.0.0.1", Enabled: true}
	must(t, s.db.Alerts().CreateChannel(ctx, channel, storage.ChannelSettings{"url": "https://127.0.0.1/hook"}, 20, s.root.ID, now))
	o["alert_channels/:id"] = channel.ID
	rule := &storage.AlertRule{ID: id("alert_rules/:id"), ProjectID: p.id, Kind: "host_offline", Name: own + "rule", Enabled: true, Severity: "low", Params: "{}"}
	must(t, s.db.Alerts().CreateRule(ctx, rule, []string{channel.ID}, 100, s.root.ID, now))
	must(t, s.db.Alerts().Apply(ctx, storage.AlertChanges{Raise: []storage.AlertRaise{{
		Rule: rule, HostID: p.host.ID, Hostname: p.host.Hostname, Subject: p.mark, Severity: "low", Title: "gone",
	}}}, now))
	delivery, err := s.db.Alerts().ClaimDelivery(ctx, channel.ID, 0, nil, future)
	must(t, err)
	if delivery == "" {
		t.Fatal("the alert was not sent to its channel")
	}
	must(t, s.db.Alerts().FinishAttempt(ctx, channel.ID, delivery, storage.DeliveryResult{Error: "refused"}, future))
	o["alert_deliveries/:id"] = delivery
	mute := &storage.AlertMute{ProjectID: p.id, HostID: p.host.ID, RuleID: rule.ID, StartsAt: now.UnixMilli(), EndsAt: future.Add(time.Hour).UnixMilli(), CreatedBy: s.root.ID}
	must(t, s.db.Alerts().CreateMute(ctx, mute, 100, now))
	o["alert_mutes/:id"] = mute.ID
	raised, _, err := s.db.Alerts().List(ctx, storage.AllHosts(), storage.AlertFilter{ProjectID: p.id, Kinds: []string{rule.Kind}})
	must(t, err)
	o["alerts/:id"] = raised[0].ID
	comment := &storage.AlertComment{AlertID: raised[0].ID, UserID: s.root.ID, Body: own + "comment"}
	must(t, s.db.Alerts().AddComment(ctx, comment, 100, now))
	o["comments/:cid"] = comment.ID
	tunnel := &storage.Tunnel{ID: id("tunnels/:id"), ProjectID: p.id, HostID: p.host.ID, UserID: member.ID, Mode: "ports", CodeHash: "x", CodeExpiresAtMs: future.UnixMilli(), CreatedAtMs: ms}
	must(t, s.db.Tunnels().Create(ctx, tunnel))
	_, err = s.db.Tunnels().Connect(ctx, tunnel.ID, "x", now)
	must(t, err)
	must(t, s.db.HostWork().Begin(ctx, &storage.HostWork{ID: id("shared/:id"), ProjectID: p.id, HostID: p.host.ID, UserID: member.ID, Kind: storage.WorkTerminal, StartedAtMs: ms}))
	must(t, s.db.HostWork().Begin(ctx, &storage.HostWork{ID: id("terminals/:id"), ProjectID: p.id, HostID: p.host.ID, UserID: member.ID, Kind: storage.WorkTerminal, StartedAtMs: ms, Kept: true}))
	if p.mark == p.id {
		s.addProjectObjects(t, p, now)
	} else { // the project has them already
		for _, route := range projectObjects {
			o[route] = s.here.objects[route]
		}
	}
	container := &storage.Container{Runtime: "docker", ID: fmt.Sprintf("%x", sha256.Sum256([]byte(sceneName.ReplaceAllString(p.mark, "")))), Name: own + "container", State: "running"}
	must(t, s.db.Containers().Save(ctx, &storage.HostSnapshot{HostID: p.host.ID, ProjectID: p.id, CollectedAtUnix: 1, Payload: []byte(`{"states":{},"runtimes":[]}`), ContentHash: "h"},
		[]*storage.Container{container}, nil, nil))
	o["containers/:cid"] = container.ID
	changed := &storage.FileVersion{
		HostID: p.host.ID, ProjectID: p.id, Path: "/etc/" + p.mark, Severity: "low", SeenAt: 1, Change: storage.ChangeChanged, Review: storage.FileOpen, StateHash: "s",
		State: storage.FileState{Type: storage.FileTypeFile},
	}
	must(t, s.db.FileIntegrity().Scan(ctx, p.host.ID, func(*storage.FileScanTx, *storage.HostSnapshot, []*storage.WatchedFile) (*storage.FileScan, error) {
		head := &storage.HostSnapshot{HostID: p.host.ID, ProjectID: p.id, CollectedAtUnix: 1, Payload: []byte("{}"), ContentHash: "h"}
		return &storage.FileScan{Head: head, Versions: []*storage.FileVersion{changed}}, nil
	}))
	o["changes/:id"] = changed.ID

	sum := sha256.Sum256([]byte("secret"))
	must(t, s.db.EnrollmentTokens().Create(ctx, &storage.EnrollmentToken{
		TokenID: id("pat-tokens/:tid"), SecretHash: sum[:], ProjectID: p.id, IssuedByUser: s.root.ID, IssuedAt: now, ExpiresAt: &future,
	}))
	uses := 5
	must(t, s.db.Projects().SetJoinEnabled(ctx, p.id, true))
	must(t, s.db.EnrollmentTokens().CreateJoinKey(ctx, &storage.JoinToken{
		EnrollmentToken: &storage.EnrollmentToken{
			TokenID: id("join-keys/:kid"), SecretHash: sum[:], ProjectID: p.id, IssuedByUser: s.root.ID, IssuedAt: now, ExpiresAt: &future, MaxUses: &uses,
		},
		JoinKey: storage.JoinKey{Door: []byte(p.mark), ServerEndpoint: "server.example:443"},
	}))
	must(t, s.db.InstallDownloadTokens().Create(ctx, &storage.InstallDownloadToken{
		DownloadID: id("install-artifacts/:did"), SecretHash: sum[:], ProjectID: p.id, IssuedByUser: s.root.ID, IssuedAt: now, ExpiresAt: future, MaxUses: 1, PATTTLSeconds: 60, PATMaxUses: 1, ServerEndpoint: "server.example:443",
	}))
	must(t, s.db.EnrollmentPresets().Create(ctx, &storage.EnrollmentPreset{
		PresetID: id("enrollment-presets/:rid"), ProjectID: p.id, Name: own + "preset", CreatedByUser: s.root.ID, CreatedAt: now, UpdatedAt: now,
	}))
	secret, err := s.db.ProjectSecrets().Create(ctx, p.id, own+"secret", "", s.root.ID, []byte("hidden"))
	must(t, err)
	o["secrets/:sid"] = secret.SecretID

	_, err = certs.EnsureCA(ctx, p.id, s.root.ID)
	must(t, err)
	issued := 1
	if p == s.there {
		issued = 2 // serials count per project: this one is not in here
	}
	for range issued {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		must(t, err)
		cert, err := certs.IssueAgentCert(ctx, pki.IssueInput{ProjectID: p.id, AgentID: agent, AgentPubKey: pub})
		must(t, err)
		o["certs/:serial"] = strconv.FormatInt(cert.Serial, 10)
	}

	// Not the present minute: a list has it only when that is over.
	used := storage.HostUsage{At: now.Truncate(time.Minute).Add(-5 * time.Minute)}
	used.Values[storage.UsageCPU] = &storage.UsageValue{Avg: 12.5, Max: 20}
	must(t, s.db.HostUsage().Insert(ctx, storage.UsageMinutes, []storage.UsageRow{{HostID: p.host.ID, HostUsage: used}}))
	o["links/:a"], o[":a/:b"] = agent, "server"

	mac := "00:00:5e:00:53:01"
	if p == s.there {
		mac = "00:00:5e:00:53:02" // a project knows its own only
	} else if p.mark != p.id {
		mac = "00:00:5e:00:53:03"
	}
	_, err = s.db.NetworkMachines().Record(ctx, p.id, p.host.ID, []storage.SeenMachine{{MAC: mac, SeenUnix: now.Unix()}})
	must(t, err)
	o["network-machines/:mac"] = mac

	// Its author may delete a report, so that is nobody who calls.
	o["reports/:rid"] = s.makeReport(t, p, s.session(t, "author-"+people, "admin", p.id, "admin"))
}

// makeReport makes a report on the host of p and returns its id once it is there.
func (s *accessServer) makeReport(t *testing.T, p *accessProject, session string) string {
	t.Helper()
	base := "/api/v1/projects/" + p.id
	w := s.do(http.MethodPost, base+"/hosts/"+p.host.ID+"/reports", session, "{}")
	var task struct{ ID, State string }
	if err := json.Unmarshal(w.Body.Bytes(), &task); err != nil || task.ID == "" {
		t.Fatalf("report: %d %s", w.Code, w.Body)
	}
	for end := time.Now().Add(30 * time.Second); task.State != "finished"; time.Sleep(5 * time.Millisecond) {
		must(t, json.Unmarshal(s.do(http.MethodGet, base+"/bulk_tasks/"+task.ID, session, "").Body.Bytes(), &task))
		if time.Now().After(end) {
			t.Fatalf("report: still %s", task.State)
		}
	}
	return task.ID
}

// projectObjects are those of a project that are about no host.
var projectObjects = []string{"inspections/:id", "inspection_runs/:id", "scripts/:id", "backups/:cid", "backup-checks/:cid", "displays/:id"}

func (s *accessServer) addProjectObjects(t *testing.T, p *accessProject, now time.Time) {
	t.Helper()
	ctx, o := t.Context(), p.objects
	inspection := &storage.Inspection{ProjectID: p.id, Name: "own inspection", Checks: []storage.InspectionCheck{{Check: "sudo", MaxAgeHours: 48, Severity: "medium"}}}
	must(t, s.db.Inspections().Create(ctx, inspection, 20, s.root.ID, now))
	o["inspections/:id"] = inspection.ID
	script := &storage.Script{ProjectID: p.id, Name: "own script", Text: "true", Interpreter: "sh", TimeoutSec: 60, UpdatedBy: s.root.ID}
	must(t, s.db.Scripts().Create(ctx, script, 100, now))
	o["scripts/:id"] = script.ID
	check := &storage.BackupCheck{ProjectID: p.id, Name: "own check", Path: "/backup/*", MaxAgeSec: 3600}
	must(t, s.db.Backups().Save(ctx, check))
	o["backups/:cid"], o["backup-checks/:cid"] = check.ID, check.ID
	display := &storage.DisplayLink{ID: "display-" + p.mark, ProjectID: p.id, Name: "own display", MadeBy: s.root.ID, CreatedAt: now}
	must(t, s.db.Displays().Create(ctx, display))
	o["displays/:id"] = display.ID
	run, err := s.db.Inspections().StartRun(ctx, inspection, s.root.ID, now)
	must(t, err)
	must(t, s.db.Inspections().FinishRun(ctx, run, "", now))
	o["inspection_runs/:id"] = run.ID
}

// role makes a role that may be given anywhere.
func (s *accessServer) role(t *testing.T, slug string, perms ...string) {
	t.Helper()
	now := time.Now().UTC()
	must(t, s.db.Roles().Create(t.Context(), &storage.Role{Slug: slug, Name: slug, IsGlobal: true, IsProject: true, CreatedAt: now, UpdatedAt: now}, perms))
}

// session makes a user with a role on the server and, when project is
// set, one in that project, and signs them in.
func (s *accessServer) session(t *testing.T, name, global, project, role string) string {
	t.Helper()
	ctx := t.Context()
	u := &user.User{ID: "u-" + name, Username: name, Role: user.Role(global), PasswordHash: storagetest.PasswordHash(), CreatedAt: time.Now().UTC()}
	must(t, s.db.Users().Create(ctx, u))
	if project != "" {
		must(t, s.db.Projects().AddMember(ctx, project, u.ID, user.Role(role)))
	}
	return s.sessionOf(t, u.ID)
}

func (s *accessServer) sessionOf(t *testing.T, userID string) string {
	t.Helper()
	id, _, hash, token, err := optoken.Generate(optoken.UserSessionPrefix)
	must(t, err)
	now := time.Now().UTC()
	must(t, s.db.AuthTokens().CreateSession(t.Context(), &storage.UserSession{
		TokenID: id, SecretHash: hash, UserID: userID, CreatedAt: now,
		ExpiresAt: now.Add(api.SessionHardTTL), IdleExpiresAt: now.Add(api.SessionIdleWindow),
	}))
	return token
}

// token makes a personal access token of userID with scopes.
func (s *accessServer) token(t *testing.T, userID string, scopes ...string) string {
	t.Helper()
	return s.tokenFor(t, userID, storage.TokenProjects{All: true}, scopes...)
}

// tokenFor is token, for some projects.
func (s *accessServer) tokenFor(t *testing.T, userID string, projects storage.TokenProjects, scopes ...string) string {
	t.Helper()
	id, _, hash, token, err := optoken.Generate(optoken.PATPrefix)
	must(t, err)
	now := time.Now().UTC()
	must(t, s.db.AuthTokens().CreatePAT(t.Context(), &storage.PAT{
		TokenID: id, SecretHash: hash, UserID: userID, Name: strings.Join(scopes, " "), Scopes: scopes, Projects: projects,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}))
	return token
}

// do sends a request; body is JSON, "" for none.
// Where a receipt is needed there is one, as if the user had just confirmed who
// they are; TestTokensTakeProof is about that.
func (s *accessServer) do(method, path, token, body string) *httptest.ResponseRecorder {
	return s.doWith(method, path, token, body, s.justConfirmed(token))
}

func (s *accessServer) justConfirmed(token string) http.Header {
	of, err := s.receiptOf(token)
	if err != nil { // no session
		return nil
	}
	receipt, _, err := confirmation.New(of, "password", time.Now())
	if err != nil {
		return nil
	}
	return http.Header{confirmation.Header: {receipt}}
}

// receiptOf is what a receipt of a session is bound to.
func (s *accessServer) receiptOf(token string) (confirmation.Of, error) {
	id, _, _ := strings.Cut(token, ".")
	session, err := s.db.AuthTokens().GetSession(context.Background(), id)
	if err != nil {
		return confirmation.Of{}, err
	}
	state, err := s.db.Users().ProofState(context.Background(), session.UserID)
	return confirmation.Of{Session: id, State: state}, err
}

// doWith is do with more headers.
func (s *accessServer) doWith(method, path, token, body string, headers http.Header) *httptest.ResponseRecorder {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, method, path, bytes.NewBufferString(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("Accept", "application/json, text/event-stream")
	maps.Copy(r.Header, headers)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.engine.ServeHTTP(w, r)
	return w
}

func (s *accessServer) get(t *testing.T, path, token string, out any) {
	t.Helper()
	w := s.do(http.MethodGet, path, token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
	}
	must(t, json.Unmarshal(w.Body.Bytes(), out))
}
