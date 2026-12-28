package access

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// hostUserRole is a role with every permission that a project can have, whose
// people work on hosts as the user hostUserName.
const hostUserRole, hostUserName = "deployer", "deploy"

// byAgent is what may arrive unwrapped from somebody whose role names a user of
// the host: what the agent does by itself for everybody, and the connections
// that any user of the host could make (docs/design/run-as-user.md). A program
// or a file of the caller's choice is never here. Add a line only for something
// that says nothing about what to run or open.
var byAgent = lines(`
	AGENT_END
	AGENT_UPGRADE
	PLUGIN_MGMT get_logs
	PLUGIN_MGMT list
	RPC config_audit
	RPC connect_check
	RPC list_config_auditors
	RPC list_security_checks
	RPC process_list
	RPC security_scan
	RPC sys_info
	TCP_CONNECT
	plugin com.example.disk-monitor.read
	plugin com.platypus.sys-autostart-linux.collect_autostart
	plugin com.platypus.sys-command-history-linux.collect_history
	plugin com.platypus.sys-containers-linux.collect_containers
	plugin com.platypus.sys-credential-files-linux.collect_credential_files
	plugin com.platypus.sys-devtools-linux.collect_devtools
	plugin com.platypus.sys-env-linux.collect_env
	plugin com.platypus.sys-files-read.hash_files
	plugin com.platypus.sys-files-read.newest_files
	plugin com.platypus.sys-git-repos-linux.collect_git_repos
	plugin com.platypus.sys-hardware-linux.collect_hardware
	plugin com.platypus.sys-logins-linux.collect_auth_events
	plugin com.platypus.sys-net-linux.list_listeners
	plugin com.platypus.sys-net-security-linux.collect_network_security
	plugin com.platypus.sys-pkg-audit-linux.collect_package_audit
	plugin com.platypus.sys-pkg-linux.changed_files
	plugin com.platypus.sys-pkg-linux.list_installed
	plugin com.platypus.sys-ssh-audit-linux.collect_ssh_config
	plugin com.platypus.sys-systemd-linux.collect_services
`)

// openWithHostUser are the routes and tools with a permission that works on
// hosts (storage.HostUserPermissions) which somebody with a user of the hosts
// may call although they do not work as that user: what they do is only in the
// database, or a report. All others have to refuse or to arrive wrapped.
var openWithHostUser = lines(`
	GET /api/v1/projects/:pid/agents/:agent_id/plugin_reports
	GET /api/v1/projects/:pid/bulk_tasks/:id
	GET /api/v1/projects/:pid/bulk_tasks/:id/hosts
	GET /api/v1/projects/:pid/bulk_tasks/:id/hosts/:seq
	GET /api/v1/projects/:pid/hosts/:hid/listeners
	GET /api/v1/projects/:pid/hosts/:hid/new_host_runs
	GET /api/v1/projects/:pid/hosts/:hid/transfers
	GET /api/v1/projects/:pid/ready_scripts
	GET /api/v1/projects/:pid/script_hosts
	GET /api/v1/projects/:pid/scripts
	GET /api/v1/projects/:pid/scripts/:id
	GET /api/v1/projects/:pid/transfers
	GET /api/v1/projects/:pid/terminals/:id/ws
	DELETE /api/v1/projects/:pid/terminals/:id
	GET /api/v1/terminals
	POST /api/v1/projects/:pid/agents/bulk/connect
	POST /api/v1/projects/:pid/agents/bulk/sys_info
	POST /api/v1/projects/:pid/bulk_tasks/:id/cancel
	POST /api/v1/projects/:pid/inventory/compare/read
	DELETE /api/v1/projects/:pid/resumable-job-schedules/:sid
	POST /api/v1/projects/:pid/resumable-jobs/:jid/cancel
	POST /api/v1/projects/:pid/transfers/:id/cancel
	list_host_listeners
	read_host_lists
`)

// testedElsewhere are routes that find nothing to do in this test.
// TestRunsAsTheUserOfTheRole in internal/operations and
// TestFilesInStepsAsTheHostUser have them.
var testedElsewhere = lines(`
	POST /api/v1/projects/:pid/bulk_tasks/:id/retry
	POST /api/v1/projects/:pid/dispatch
	POST /api/v1/projects/:pid/package_updates/install
	POST /api/v1/projects/:pid/agents/:agent_id/fs/preview-token
	GET /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id
	PUT /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id
	POST /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id/direct
	POST /api/v1/projects/:pid/agents/:agent_id/fs/read/direct
	POST /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id/finish
`)

func lines(list string) map[string]bool {
	out := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(list), "\n") {
		out[strings.TrimSpace(line)] = true
	}
	return out
}

// arrivals writes down what a server asks of an agent.
type arrivals struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (a *arrivals) take() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := slices.Sorted(maps.Keys(a.seen))
	a.seen = map[string]bool{}
	return out
}

func (a *arrivals) add(what string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seen[what] = true
}

// wait gives a slow machine time for what has to arrive.
func (a *arrivals) wait(want string) {
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		a.mu.Lock()
		here := a.seen[want] || a.seen["as "+hostUserName+": "+want]
		a.mu.Unlock()
		if here {
			return
		}
	}
}

// answer notes a stream and refuses it.
func (a *arrivals) answer(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	prefix, typ, metadata := "", hdr.GetType(), hdr.GetMetadata()
	if typ == v2pb.StreamType_STREAM_TYPE_AS_USER {
		var as v2pb.AsUserRequest
		if err := proto.Unmarshal(metadata, &as); err != nil {
			a.add("AS_USER without a request")
			return
		}
		prefix, typ, metadata = "as "+as.GetUser()+": ", as.GetType(), as.GetMetadata()
	}
	name := strings.TrimPrefix(typ.String(), "STREAM_TYPE_")
	switch typ {
	case v2pb.StreamType_STREAM_TYPE_RPC:
		var req v2pb.RpcRequest
		if err := link.ReadFrame(stream, &req); err != nil {
			a.add(prefix + "RPC without a request")
			return
		}
		name = "RPC " + oneofName(&req, "payload")
		if call := req.GetPluginCall(); call != nil {
			name = "plugin " + call.GetPluginId() + "." + call.GetMethod()
		}
		a.add(prefix + name)
		_ = link.WriteFrame(stream, &v2pb.RpcResponse{Error: "only written down"})
		return
	case v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT:
		var req v2pb.PluginMgmtRequest
		_ = proto.Unmarshal(metadata, &req)
		name += " " + oneofName(&req, "op")
	case v2pb.StreamType_STREAM_TYPE_DIRECT:
		var req v2pb.DirectRequest
		_ = proto.Unmarshal(metadata, &req)
		prefix = "as " + req.GetUser() + ": "
		name += " " + oneofName(&req, "allowed")
	}
	a.add(prefix + name)
	_ = link.WriteFrame(stream, &v2pb.StreamReject{Code: "unsupported_type", Message: "only written down"})
}

func oneofName(m proto.Message, of string) string {
	r := m.ProtoReflect()
	one := r.Descriptor().Oneofs().ByName("")
	for i := range r.Descriptor().Oneofs().Len() {
		if d := r.Descriptor().Oneofs().Get(i); string(d.Name()) == of {
			one = d
		}
	}
	if one == nil {
		return "?"
	}
	if f := r.WhichOneof(one); f != nil {
		return string(f.Name())
	}
	return "nothing"
}

// writesDown links an agent to here that writes down what arrives.
func (s *agentServer) writesDown(t *testing.T) *arrivals {
	t.Helper()
	a := &arrivals{seen: map[string]bool{}}
	features := []string{
		plugincompat.FeatureRunAsUser, plugincompat.FeatureTCPConnect, plugincompat.FeatureSSH, "file_upload_parts", "disk_space", "agent_end",
	}
	sess := s.connect(t, s.here)
	must(t, s.db.Hosts().SetAgentSupport(t.Context(), s.here.host.AgentID, &plugincompat.Advertisement{Features: features}))
	go serve(sess, a.answer)
	return a
}

// quiet waits until the server has read what it reads by itself from an agent
// that connects.
func (a *arrivals) quiet(t *testing.T) {
	t.Helper()
	time.Sleep(time.Second)
	for range 60 {
		if len(a.take()) == 0 {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("the server does not stop asking the agent")
}

// result is what came of a call.
type result struct {
	arrived []string
	answer  string
}

// refused says that the call was refused because of the user of the hosts.
func (r result) refused() bool {
	return strings.Contains(r.answer, "works on hosts as the user "+hostUserName)
}

// everyCall calls every route and every tool with token.
func (s *agentServer) everyCall(t *testing.T, a *arrivals, token string) map[string]result {
	t.Helper()
	out := map[string]result{}
	tools := s.tools(t)
	for _, name := range slices.Sorted(maps.Keys(tools)) {
		answer := patiently(func() string {
			return s.callTool(t, tools[name], s.here.id, s.here.host.ID, s.here.objects, token)
		})
		out[name] = result{answer: answer, arrived: a.take()}
	}
	docs, rules, open := documentedRoutes(t), parseRules(t, routeRules), s.openTasks(t)
	for _, name := range routeOrder(rules) {
		if skipped(name, rules[name]) {
			continue
		}
		r := result{answer: patiently(func() string {
			if strings.HasSuffix(name, "/ws") {
				return s.dialRoute(t, name, token)
			}
			if op, ok := docs[name]; ok && !op.WebUI {
				return s.exampleAs(t, name, op, token).Body.String()
			}
			_, answer := s.call(t, name, s.here.id, s.here.objects, token)
			return answer
		})}
		if !strings.HasPrefix(name, "GET ") {
			s.tasksEnd(t, name, open)
		}
		if want := mustReach[name]; want != "" && !r.refused() {
			a.wait(want)
		}
		r.arrived = a.take()
		out[name] = r
	}
	return out
}

// openTasks counts the bulk tasks that have not ended.
func (s *accessServer) openTasks(t *testing.T) (n int) {
	t.Helper()
	must(t, s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM bulk_tasks WHERE finished_at IS NULL`).Scan(&n))
	return n
}

// tasksEnd waits for the task that a call started, which goes on after the
// answer: else nothing has arrived only because nothing has begun. open are
// those of the fixture, which nobody runs.
func (s *accessServer) tasksEnd(t *testing.T, name string, open int) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); s.openTasks(t) > open; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: its task does not end", name)
		}
	}
}

// patiently calls again while the server says that there were too many calls:
// such an answer would hide what the call does.
func patiently(call func() string) string {
	answer := call()
	for range 100 {
		if !strings.Contains(answer, "rate limit exceeded") {
			break
		}
		time.Sleep(200 * time.Millisecond)
		answer = call()
	}
	return answer
}

// skipped are routes that would end the test: signing out, and what takes the
// host or the project away.
func skipped(name, need string) bool {
	return need == needNothing || need == needAgentCert || strings.HasSuffix(name, "/auth/logout") ||
		name == "DELETE /api/v1/projects/:pid" || name == "DELETE /api/v1/projects/:pid/hosts/:hid" ||
		strings.HasSuffix(name, "/hosts/:hid/reject") || strings.HasSuffix(name, "/hosts/:hid/remove") || strings.HasSuffix(name, "/hosts/:hid/replace")
}

// dialRoute opens a WebSocket, sends a size, and returns the answer to one that
// is refused.
func (s *agentServer) dialRoute(t *testing.T, name, token string) string {
	t.Helper()
	_, route, _ := strings.Cut(name, " ")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(s.srv.URL, "http") + pathOf(t, route, s.here.id, s.here.objects) + "?protocol=vnc&port=5900"
	ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{ //nolint:bodyclose // the package has read it
		Subprotocols: []string{"tty"}, HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
		HTTPClient: &http.Client{Transport: &http.Transport{}},
	})
	if err != nil {
		if resp == nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	defer func() { _ = ws.CloseNow() }()
	_ = ws.Write(ctx, websocket.MessageBinary, []byte(`1{"columns":80,"rows":24}`))
	_, _, _ = ws.Read(ctx)
	return ""
}

// hostUserSession is somebody in here whose role names a user of the hosts.
func (s *accessServer) hostUserSession(t *testing.T) string {
	t.Helper()
	perms := slices.DeleteFunc(s.permissions(t), func(p string) bool { return serverPermissions[p] })
	now := time.Now().UTC()
	must(t, s.db.Roles().Create(t.Context(), &storage.Role{Slug: hostUserRole, Name: hostUserRole, IsProject: true, HostUser: hostUserName, CreatedAt: now, UpdatedAt: now}, perms))
	return s.session(t, "li", "viewer", s.here.id, hostUserRole)
}

// mustReach are calls by an administrator that have to arrive at the agent, so
// that a test which sees nothing cannot pass.
var mustReach = map[string]string{
	"POST /api/v1/projects/:pid/agents/:agent_id/exec":                 "RPC exec",
	"POST /api/v1/projects/:pid/agents/bulk/exec":                      "RPC exec",
	"POST /api/v1/projects/:pid/scripts/:id/run":                       "RPC exec",
	"POST /api/v1/projects/:pid/package_updates/check":                 "RPC exec",
	"GET /api/v1/projects/:pid/agents/:agent_id/ssh/ws":                "SSH",
	"GET /api/v1/projects/:pid/agents/:agent_id/terminal/ws":           "PROCESS_OPEN",
	"GET /api/v1/projects/:pid/hosts/:hid/containers/:cid/logs":        "PROCESS_OPEN",
	"DELETE /api/v1/projects/:pid/agents/:agent_id/fs/remove":          "RPC delete",
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/write":              "FILE_WRITE",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/archive":           "FILE_ARCHIVE",
	"DELETE /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id": "PLUGIN_MGMT uninstall",
	"exec":    "RPC exec",
	"fs_read": "FILE_READ",
}

// arriveAs are calls that have to arrive as the user of the host.
var arriveAs = map[string]string{
	"POST /api/v1/projects/:pid/agents/:agent_id/exec":              "RPC exec",
	"POST /api/v1/projects/:pid/agents/bulk/exec":                   "RPC exec",
	"POST /api/v1/projects/:pid/scripts/:id/run":                    "RPC exec",
	"POST /api/v1/projects/:pid/package_updates/check":              "RPC exec",
	"GET /api/v1/projects/:pid/agents/:agent_id/ssh/ws":             "SSH",
	"GET /api/v1/projects/:pid/agents/:agent_id/terminal/ws":        "PROCESS_OPEN",
	"GET /api/v1/projects/:pid/hosts/:hid/containers/:cid/logs":     "PROCESS_OPEN",
	"POST /api/v1/projects/:pid/hosts/:hid/containers/:cid/restart": "RPC exec",
	"GET /api/v1/projects/:pid/agents/:agent_id/fs/list":            "RPC list_dir",
	"GET /api/v1/projects/:pid/agents/:agent_id/fs/read":            "FILE_READ",
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/write":           "FILE_WRITE",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/archive":        "FILE_ARCHIVE",
	"DELETE /api/v1/projects/:pid/agents/:agent_id/fs/remove":       "RPC delete",
	"POST /api/v1/projects/:pid/agents/:agent_id/fs/uploads":        "FILE_UPLOAD",
	"exec":    "RPC exec",
	"fs_list": "RPC list_dir",
	"fs_read": "FILE_READ",
}

// Whoever has a role that names a user of the hosts gets nothing done there with
// the rights of the agent: every route and every tool, with an agent that
// writes down what arrives.
func TestNothingArrivesWithoutTheHostUser(t *testing.T) {
	s := newAgentServer(t)
	a := s.writesDown(t)
	li, root := s.hostUserSession(t), s.sessionOf(t, s.root.ID)
	a.quiet(t)
	needs := parseRules(t, routeRules)
	maps.Copy(needs, parseRules(t, toolRules))
	got := s.everyCall(t, a, li)
	for name, r := range got {
		s.checkHostUser(t, name, needs[name], r)
	}
	for name := range openWithHostUser {
		if r, ok := got[name]; !ok || r.refused() {
			t.Errorf("%s: take it out of openWithHostUser: %s", name, r.answer)
		}
	}
	for name, want := range arriveAs {
		if want = "as " + hostUserName + ": " + want; !slices.Contains(got[name].arrived, want) {
			t.Errorf("%s: %v arrived, want %q: %s", name, got[name].arrived, want, got[name].answer)
		}
	}
	all := s.everyCall(t, a, root)
	for name, want := range mustReach {
		if !slices.Contains(all[name].arrived, want) {
			t.Errorf("%s by an administrator: %v arrived, want %q: %s", name, all[name].arrived, want, all[name].answer)
		}
	}
}

// What takes several calls stays with the user of the host: the parts of an
// upload, and a preview link, which has no session.
func TestFilesInStepsAsTheHostUser(t *testing.T) {
	s := newAgentServer(t)
	li := s.hostUserSession(t)
	a := &arrivals{seen: map[string]bool{}}
	sess := s.connect(t, s.here)
	must(t, s.db.Hosts().SetAgentSupport(t.Context(), s.here.host.AgentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureRunAsUser, "file_upload_parts", plugincompat.FeatureDirect}}))
	go serve(sess, a.receive)
	a.quiet(t)
	files := "/api/v1/projects/" + s.here.id + "/agents/" + s.here.host.AgentID + "/fs/"
	call := func(method, path, token, body string) (int, map[string]any) {
		t.Helper()
		w := s.do(method, path, token, body)
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	only := func(what string, want ...string) {
		t.Helper()
		if got := a.take(); !slices.Equal(got, want) {
			t.Errorf("%s: %v arrived, want %q", what, got, want)
		}
	}

	code, up := call(http.MethodPost, files+"uploads", li, `{"path":"/srv/f","size":3}`)
	id, _ := up["transfer_id"].(string)
	if code != http.StatusCreated || id == "" {
		t.Fatalf("start: %d %v", code, up)
	}
	only("start", "as deploy: FILE_UPLOAD")
	if code, up = call(http.MethodGet, files+"uploads/"+id, li, ""); code != http.StatusOK {
		t.Errorf("status: %d %v", code, up)
	}
	for _, what := range a.take() {
		if what != "as deploy: FILE_UPLOAD" {
			t.Errorf("status: %q arrived", what)
		}
	}
	must(t, s.db.AdminSettings().Upsert(t.Context(), settings.KeyDirectEnabled, "true", s.root.ID, time.Now()))
	must(t, s.db.Projects().SetDirectEnabled(t.Context(), s.here.id, true))
	if code, up = call(http.MethodPost, files+"uploads/"+id+"/direct", li, "{}"); code != http.StatusBadGateway {
		t.Errorf("direct: %d %v", code, up)
	}
	only("direct", "as deploy: DIRECT upload_id")
	code, up = call(http.MethodPut, files+"uploads/"+id+"?offset=0&chain="+strings.Repeat("00", 32), li, "abc")
	if code != http.StatusOK {
		t.Errorf("part: %d %v", code, up)
	}
	only("part", "as deploy: FILE_UPLOAD")
	code, up = call(http.MethodPost, files+"uploads/"+id+"/finish", li, "{}")
	for wait := time.Now(); up["status"] != "done"; code, up = call(http.MethodGet, files+"uploads/"+id, li, "") {
		if code >= 300 || time.Since(wait) > 10*time.Second {
			t.Fatalf("finish: %d %v", code, up)
		}
		time.Sleep(20 * time.Millisecond)
	}
	only("finish", "as deploy: FILE_UPLOAD")

	code, link := call(http.MethodPost, files+"preview-token", li, `{"path":"/srv/f"}`)
	address, _ := link["url"].(string)
	if code != http.StatusOK || !strings.Contains(address, "&as=deploy&") && !strings.Contains(address, "?as=deploy&") {
		t.Fatalf("preview link: %d %v", code, link)
	}
	call(http.MethodGet, address, "", "")
	only("preview", "as deploy: FILE_READ", "as deploy: RPC stat")
	for _, other := range []string{"", "as=&", "as=root&"} {
		if code, _ := call(http.MethodGet, strings.Replace(address, "as=deploy&", other, 1), "", ""); code != http.StatusUnauthorized {
			t.Errorf("preview with %q instead of the user: %d", other, code)
		}
		if got := a.take(); len(got) != 0 {
			t.Errorf("preview with %q: %v arrived", other, got)
		}
	}
}

// receive is answer for an agent that takes uploads.
func (a *arrivals) receive(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	var as v2pb.AsUserRequest
	if hdr.GetType() != v2pb.StreamType_STREAM_TYPE_AS_USER || proto.Unmarshal(hdr.GetMetadata(), &as) != nil || as.GetType() != v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD {
		a.answer(hdr, stream)
		return
	}
	a.add("as " + as.GetUser() + ": FILE_UPLOAD")
	reply := &v2pb.FileUploadReply{Target: &v2pb.FileUploadTarget{}}
	var req v2pb.FileUploadRequest
	_ = proto.Unmarshal(as.GetMetadata(), &req)
	switch {
	case req.GetPart() != nil:
		for ch := new(v2pb.FileChunk); !ch.GetEof() && link.ReadFrame(stream, ch) == nil; {
			reply.ReceivedBytes += int64(len(ch.GetData()))
		}
	case req.GetFinish() != nil:
		reply.Done = true
	}
	_ = link.WriteFrame(stream, reply)
}

func (s *agentServer) checkHostUser(t *testing.T, name, need string, r result) {
	t.Helper()
	wrapped := false
	for _, what := range r.arrived {
		if strings.HasPrefix(what, "as "+hostUserName+": ") {
			wrapped = true
		} else if !byAgent[what] {
			t.Errorf("%s: %q arrived without the user of the host", name, what)
		}
	}
	works := slices.ContainsFunc(strings.Fields(need), func(p string) bool { return slices.Contains(storage.HostUserPermissions, p) })
	if works && !strings.HasPrefix(need, "everywhere") && !wrapped && !r.refused() && !openWithHostUser[name] && !testedElsewhere[name] {
		t.Errorf("%s needs %s: it is not refused, nothing arrived as %s, and it is not in openWithHostUser: %.300s", name, need, hostUserName, r.answer)
	}
}
