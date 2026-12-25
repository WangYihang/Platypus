package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// dropAgent is an agent with shells that wait, whose place for dropped files is
// what the test says, and which writes down as whom each upload comes.
type dropAgent struct {
	mu      sync.Mutex
	place   *v2pb.DropPlaceReply
	asked   []string
	uploads []string
}

func (a *dropAgent) serve(peer *link.Session) {
	for {
		hdr, st, err := peer.Accept()
		if err != nil {
			return
		}
		go a.answer(hdr.GetType(), hdr.GetMetadata(), "agent", st)
	}
}

func (a *dropAgent) answer(typ v2pb.StreamType, meta []byte, as string, st io.ReadWriteCloser) {
	switch typ {
	case v2pb.StreamType_STREAM_TYPE_AS_USER:
		var req v2pb.AsUserRequest
		_ = proto.Unmarshal(meta, &req)
		as = req.GetUser()
		if req.GetSignedIn() {
			as += " signed in"
		}
		a.answer(req.GetType(), req.GetMetadata(), as, st)
	case v2pb.StreamType_STREAM_TYPE_DROP_PLACE:
		var req v2pb.DropPlaceRequest
		_ = proto.Unmarshal(meta, &req)
		a.mu.Lock()
		a.asked = append(a.asked, fmt.Sprint(as, " ", req.GetTerminalPid(), req.GetDesktop().GetClientName()))
		_ = link.WriteFrame(st, a.place)
		a.mu.Unlock()
		_ = st.Close()
	case v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD:
		var req v2pb.FileUploadRequest
		_ = proto.Unmarshal(meta, &req)
		what := "finish"
		if o := req.GetOpen(); o != nil {
			what = fmt.Sprintf("%s exact=%v", o.GetPath(), o.GetExact())
		}
		a.mu.Lock()
		a.uploads = append(a.uploads, as+": "+what)
		a.mu.Unlock()
		_ = link.WriteFrame(st, &v2pb.FileUploadReply{Done: true})
		_ = st.Close()
	default:
		_ = link.WriteFrame(st, &v2pb.ProcessOpenResponse{Pid: 77})
		_, _ = io.Copy(io.Discard, st)
	}
}

func (a *dropAgent) took() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.uploads
	a.uploads = nil
	return out
}

type dropEnv struct {
	*agentRouteFixture
	t     *testing.T
	agent *dropAgent
	srv   *httptest.Server
	hub   *share.Hub
	rec   *activity.Recorder
}

func newDropEnv(t *testing.T) *dropEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	e := &dropEnv{agentRouteFixture: newAgentRouteFixture(t, "agent-drop"), t: t, agent: &dropAgent{}, hub: share.NewHub()}
	e.support(plugincompat.FeatureDropPlace)
	near, far := net.Pipe()
	peers := make(chan *link.Session, 1)
	go func() {
		s, _ := link.NewServerSession(near)
		peers <- s
	}()
	sess, err := link.NewClientSession(far)
	if err != nil {
		t.Fatal(err)
	}
	peer := <-peers
	t.Cleanup(func() { _ = sess.Close(); _ = peer.Close() })
	go e.agent.serve(peer)
	links := core.NewAgentLinkService()
	links.Register(e.AgentID, sess)

	e.rec = activity.New(e.DB)
	audit := operations.NewTransferAudit(e.rec)
	signer, err := NewPreviewSigner()
	if err != nil {
		t.Fatal(err)
	}
	files := FileArchiveDeps{
		Service: links, RBAC: e.RBAC, Recorder: NewDBTransferRecorder(e.DB), Cancels: NewTransferCancelRegistry(), Activity: audit,
		Uploads: operations.NewFileUploads(e.DB, links, &testUploadPolicy{keep: time.Hour}, audit), PreviewSigner: signer,
	}
	r := gin.New()
	var open sync.WaitGroup // the server does not wait for WebSockets
	r.Use(func(c *gin.Context) {
		open.Add(1)
		defer open.Done()
		c.Next()
	})
	RegisterV2TerminalRoute(r, links, e.RBAC, recording.New(e.DB, t.TempDir(), true), e.hub)
	RegisterV2FileArchiveRoutes(r, files)
	RegisterV1ShareRoutes(r, e.RBAC, e.hub, nil, files)
	e.srv = httptest.NewServer(r)
	t.Cleanup(func() { e.srv.Close(); open.Wait() })
	return e
}

func (e *dropEnv) support(features ...string) {
	e.t.Helper()
	features = append(features, plugincompat.FeatureRunAsUser, plugincompat.FeatureFileUploadParts)
	if err := e.DB.Hosts().SetAgentSupport(e.t.Context(), e.AgentID, &plugincompat.Advertisement{Features: features}); err != nil {
		e.t.Fatal(err)
	}
}

// member is somebody whose role names a user of the hosts, or nobody.
func (e *dropEnv) member(name, hostUser string, perms ...string) string {
	e.t.Helper()
	if err := e.DB.Roles().Create(e.t.Context(), &storage.Role{Slug: name, Name: name, IsProject: true, HostUser: hostUser, CreatedAt: time.Now()}, perms); err != nil {
		e.t.Fatal(err)
	}
	u := seedUserForAPITest(e.t, e.DB, name, user.RoleViewer)
	if err := e.DB.Projects().AddMember(e.t.Context(), e.ProjectID, u.ID, user.Role(name)); err != nil {
		e.t.Fatal(err)
	}
	return mintSessionForTest(e.t, e.DB, u)
}

func (e *dropEnv) terminal(token string) (id string) {
	e.t.Helper()
	p, _ := dialPage(e.t, e.srv, token, e.URL("/terminal/ws"))
	p.send(websocket.MessageBinary, `1{"columns":80,"rows":24}`)
	var m shareMessage
	if err := json.Unmarshal([]byte(p.until(`7{"id"`)[1:]), &m); err != nil {
		e.t.Fatal(err)
	}
	return m.ID
}

func (e *dropEnv) post(token, path string, body map[string]any, out any) int {
	e.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(e.t.Context(), http.MethodPost, e.srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			e.t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func (e *dropEnv) place(token, id string, reply *v2pb.DropPlaceReply) (int, dropPlacesJSON) {
	e.t.Helper()
	e.agent.mu.Lock()
	e.agent.place = reply
	e.agent.mu.Unlock()
	var out dropPlacesJSON
	return e.post(token, "/api/v1/projects/"+e.ProjectID+"/shared/"+id+"/drop", nil, &out), out
}

func (e *dropEnv) upload(token string, body map[string]any) (int, uploadAnswer) {
	e.t.Helper()
	var a uploadAnswer
	return e.post(token, e.URL("/fs/uploads"), body, &a), a
}

func (e *dropEnv) want(what string, want ...string) {
	e.t.Helper()
	if got := e.agent.took(); !slices.Equal(got, want) {
		e.t.Errorf("%s: %q arrived, want %q", what, got, want)
	}
}

var dropPerms = []string{"projects:read", "hosts:read", "hosts:exec", "files:write", "files:read"}

func annas(sure bool, why string) *v2pb.DropPlaceReply {
	return &v2pb.DropPlaceReply{Place: &v2pb.DropPlace{Folder: "/home/anna/app", User: "anna"}, Sure: sure, Why: why}
}

// A dropped file belongs to who works in the terminal, in all its steps and
// when it starts again, and the activity log says so.
func TestDroppedFile(t *testing.T) {
	e := newDropEnv(t)
	id := e.terminal(e.Token)
	code, p := e.place(e.Token, id, annas(true, ""))
	if code != http.StatusOK || !p.Sure || p.Folder != "/home/anna/app" || p.User != "anna" || p.AgentID != e.AgentID || p.OS != "linux" {
		t.Fatalf("place: %d %+v", code, p)
	}
	if want := []string{"agent 77"}; !slices.Equal(e.agent.asked, want) {
		t.Errorf("asked %q, want %q", e.agent.asked, want)
	}
	// The user of the terminal is another one by now: the file keeps its own.
	e.place(e.Token, id, &v2pb.DropPlaceReply{Place: &v2pb.DropPlace{Folder: "/root", User: "root", AsAgent: true}, Sure: true})
	body := map[string]any{"folder": p.Folder, "name": "photos/cat.jpg", "drop_ticket": p.Ticket, "mkdirs": true}
	code, st := e.upload(e.Token, body)
	if code != http.StatusCreated {
		t.Fatalf("start: %d %+v", code, st)
	}
	e.want("start", "anna: /home/anna/app/photos/cat.jpg exact=true")
	if code = e.post(e.Token, e.URL("/fs/uploads/"+st.TransferID+"/finish"), nil, nil); code != http.StatusAccepted {
		t.Fatal(code)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if ft, err := e.DB.FileTransfers().Get(t.Context(), st.TransferID); err != nil || time.Now().After(end) {
			t.Fatal("no end", err)
		} else if ft.Status == storage.TransferStatusDone {
			break
		}
	}
	e.want("finish", "anna: finish")
	if code, st = e.upload(e.Token, map[string]any{"again": st.TransferID}); code != http.StatusCreated {
		t.Fatalf("again: %d %+v", code, st)
	}
	e.want("again", "anna: /home/anna/app/photos/cat.jpg exact=true")

	// A folder that somebody typed may be reached through a link.
	body["folder"] = "/srv"
	e.upload(e.Token, body)
	e.want("typed", "anna: /srv/photos/cat.jpg exact=false")

	e.rec.Close()
	rows, _, err := e.DB.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{ProjectID: &e.ProjectID, Categories: []string{storage.CategoryFile}})
	if err != nil || len(rows) != 1 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for _, want := range []string{`"host_user":"anna"`, `"origin":"terminal"`} {
		if !strings.Contains(rows[0].Meta, want) || rows[0].TargetLabel != "/home/anna/app/photos/cat.jpg" {
			t.Errorf("no %s in %s %s", want, rows[0].TargetLabel, rows[0].Meta)
		}
	}
}

// Only who opened a terminal gets a ticket, which is good for them and this
// host, and only as far as their role goes.
func TestDropPlace_Access(t *testing.T) {
	e := newDropEnv(t)
	id := e.terminal(e.Token)
	_, p := e.place(e.Token, id, annas(true, ""))
	guest := e.member("guest", "", slices.Concat(dropPerms, []string{"recordings:read"})...)
	if code, _ := e.place(guest, id, annas(true, "")); code != http.StatusNotFound {
		t.Errorf("a guest who may write files: %d", code)
	}
	looks := e.member("looks", "", "projects:read", "hosts:read", "hosts:exec")
	if code, _ := e.place(looks, e.terminal(looks), annas(true, "")); code != http.StatusForbidden {
		t.Errorf("without files:write: %d", code)
	}
	body := map[string]any{"folder": "/srv", "name": "f", "drop_ticket": p.Ticket}
	if code, _ := e.upload(guest, body); code != http.StatusBadRequest {
		t.Errorf("the ticket of somebody else: %d", code)
	}
	for _, forged := range []string{"x", "x.y", p.Ticket[1:], strings.Replace(p.Ticket, ".", "A.", 1)} {
		if code, _ := e.upload(e.Token, map[string]any{"folder": "/srv", "name": "f", "drop_ticket": forged}); code != http.StatusBadRequest {
			t.Errorf("%.20s: %d", forged, code)
		}
	}
	for _, name := range []string{"", "..", "a/../b", "/etc/passwd", "a//b", "a\nb", "a/."} {
		body["name"] = name
		if code, _ := e.upload(e.Token, body); code != http.StatusBadRequest {
			t.Errorf("name %q: %d", name, code)
		}
	}
	e.want("what is refused")
}

// A role that names deploy writes as deploy or not at all.
func TestDropPlace_HostUser(t *testing.T) {
	e := newDropEnv(t)
	li := e.member("li", "deploy", dropPerms...)
	id := e.terminal(li)
	deploys := &v2pb.DropPlaceReply{Place: &v2pb.DropPlace{Folder: "/srv/app", User: "deploy"}, Sure: true}
	for name, c := range map[string]struct {
		reply  *v2pb.DropPlaceReply
		sure   bool
		why    string
		folder string
	}{
		"own":        {deploys, true, "", "/srv/app"},
		"of another": {annas(true, ""), false, operations.DropOtherUser, "/home/anna/app"},
		"not sure":   {annas(false, "program"), false, "program", "/home/anna/app"},
	} {
		_, p := e.place(li, id, c.reply)
		if p.Sure != c.sure || p.Why != c.why || p.Folder != c.folder || p.User != "deploy" || p.People != nil {
			t.Errorf("%s: %+v", name, p)
		}
		if code, a := e.upload(li, map[string]any{"folder": "/srv", "name": "f", "drop_ticket": p.Ticket}); code != http.StatusCreated {
			t.Errorf("%s: %d %+v", name, code, a)
		}
		e.want(name, "deploy: /srv/f exact=false")
	}

	// The ticket of a role that named nobody is worth nothing once it names deploy.
	bo := e.member("bo", "", dropPerms...)
	bos := e.terminal(bo)
	_, anna := e.place(bo, bos, annas(true, ""))
	_, root := e.place(bo, bos, &v2pb.DropPlaceReply{Place: &v2pb.DropPlace{Folder: "/root", User: "root", AsAgent: true}, Sure: true})
	if _, err := e.DB.ExecContext(t.Context(), "UPDATE roles SET host_user = 'deploy' WHERE slug = 'bo'"); err != nil {
		t.Fatal(err)
	}
	for user, ticket := range map[string]string{"anna": anna.Ticket, "root": root.Ticket} {
		if code, _ := e.upload(bo, map[string]any{"folder": "/srv", "name": "f", "drop_ticket": ticket}); code != http.StatusForbidden {
			t.Errorf("as %s: %d", user, code)
		}
	}
	e.want("after the change")
}

// What the agent does not know is asked of the person.
func TestDropPlace_NotSure(t *testing.T) {
	e := newDropEnv(t)
	id := e.terminal(e.Token)
	people := []*v2pb.DropPlace{{Folder: `C:\Users\anna\Downloads`, User: `WIN\anna`, SignedIn: true}, {Folder: "/x", User: ""}}
	_, p := e.place(e.Token, id, &v2pb.DropPlaceReply{Why: "signed_out", People: people})
	if p.Sure || p.Folder != "" || p.User != "" || len(p.People) != 2 || p.People[1].Folder != "" {
		t.Fatalf("%+v", p)
	}
	e.upload(e.Token, map[string]any{"folder": "/srv", "name": "f", "drop_ticket": p.People[0].Ticket})
	e.upload(e.Token, map[string]any{"folder": "/srv", "name": "f", "drop_ticket": p.Ticket})
	e.want("as whom", `WIN\anna signed in: /srv/f exact=false`, "agent: /srv/f exact=false")
	// A name with a line break is no folder: without the break it is another one.
	if _, p = e.place(e.Token, id, &v2pb.DropPlaceReply{Place: &v2pb.DropPlace{Folder: "/a\nb", User: "anna"}, Sure: true}); p.Sure || p.Folder != "" || p.Why != "folder" {
		t.Errorf("%+v", p)
	}
	if code, _ := e.place(e.Token, id, &v2pb.DropPlaceReply{Error: "not_found"}); code != http.StatusNotFound {
		t.Errorf("an ended terminal: %d", code)
	}
	e.support()
	asked := len(e.agent.asked)
	if _, p = e.place(e.Token, id, annas(true, "")); p.Sure || p.Why != operations.DropOldAgent || len(e.agent.asked) != asked {
		t.Errorf("an old agent: %+v", p)
	}
}

func TestPathInFolder(t *testing.T) {
	for in, want := range map[[3]string]string{
		{"linux", "/", "a b/ç.txt"}:              "/a b/ç.txt",
		{"linux", "/srv/", `a\b:c`}:              `/srv/a\b:c`,
		{"linux", "/srv", "CON"}:                 "/srv/CON",
		{"windows", `C:\`, "a/b.txt"}:            `C:\a\b.txt`,
		{"windows", `C:\x`, "comma.txt"}:         `C:\x\comma.txt`,
		{"windows", `C:\x`, `a\b`}:               "",
		{"windows", `C:\x`, "a:b"}:               "",
		{"windows", `C:\x`, "nul"}:               "",
		{"windows", `C:\x`, "com1.tar.gz"}:       "",
		{"windows", `C:\x`, "lpt²"}:              "",
		{"windows", `C:\x`, "aux .txt"}:          "",
		{"windows", `C:\x`, "a./b"}:              "",
		{"linux", "", "a"}:                       "",
		{"linux", "/", strings.Repeat("ü", 128)}: "",
		{"linux", "/", strings.Repeat("a/", 70)}: "",
		{"linux", "/", "a\u0085b"}:               "",
		{"linux", "/", "../a"}:                   "",
	} {
		got, err := operations.PathInFolder(in[0], in[1], in[2])
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}
