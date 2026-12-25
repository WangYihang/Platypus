package operations

import (
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// dockerHost is db-a with a runtime that answers each command with run, and
// writes down the arguments after the program of the runtime.
type dockerHost struct {
	*fixture
	mu       sync.Mutex
	commands []string
}

type ran struct {
	stdout, stderr string
	code           int32
}

func newDockerHost(t *testing.T, run func(command string) ran) *dockerHost {
	t.Helper()
	d := &dockerHost{fixture: newFixture(t)}
	do := func(program string, args []string) ran {
		if program != "/usr/bin/env" || !slices.Equal(args[:len(containerEnv)], containerEnv) {
			t.Errorf("ran %s %v", program, args)
		}
		command := strings.Join(args[len(containerEnv):], " ")
		d.mu.Lock()
		d.commands = append(d.commands, command)
		d.mu.Unlock()
		return run(command)
	}
	links := newLinks()
	links.Register(d.dbA.AgentID, fakeStreamSession(t, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
		if hdr.Type != v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN {
			answerRPC(stream, func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
				if req.GetExec() == nil {
					// The collection after an action.
					return pluginReply(map[string]any{"done": true, "items": []map[string]any{
						{"item": "runtime", "runtime": "docker", "status": "ok"},
						{"item": "container", "runtime": "docker", "id": webID, "name": "web", "state": "exited"},
					}})
				}
				r := do(req.GetExec().Command, req.GetExec().Args)
				return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{ExitCode: r.code, Stdout: []byte(r.stdout), Stderr: []byte(r.stderr)}}}
			})
			return
		}
		var req v2pb.ProcessOpenRequest
		if err := proto.Unmarshal(hdr.Metadata, &req); err != nil || req.Pty {
			t.Errorf("open %v, %v", &req, err)
		}
		r := do(req.Command, req.Args)
		_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 1})
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte(r.stdout)}})
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stderr{Stderr: []byte(r.stderr)}})
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Exit{Exit: &v2pb.ExitInfo{Code: r.code}}})
	}))
	d.svc = New(Deps{DB: d.db, Links: links})
	seedContainers(t, d.fixture, d.dbA, 1)
	activity.SetRecorder(activity.New(d.db))
	t.Cleanup(func() { activity.SetRecorder(nil) })
	return d
}

// webID is the container that seedContainers makes.
var webID = strings.Repeat("0", 64)

// ranCommands returns what ran since the last call.
func (d *dockerHost) ranCommands() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.commands
	d.commands = nil
	return out
}

// rows are the activity rows with this action, newest first.
func (d *dockerHost) rows(t *testing.T, action string) []*storage.Activity {
	t.Helper()
	activity.GetRecorder().Close() // Writes what is queued.
	activity.SetRecorder(activity.New(d.db))
	rows, _, err := d.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{action}})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// target names the host as the REST routes do.
func (d *dockerHost) target() HostTarget {
	return HostTarget{Project: d.dbA.ProjectID, HostID: d.dbA.ID}
}

func (d *dockerHost) operator() *Caller { return d.rest("operator") }

func (d *dockerHost) rest(role string) *Caller {
	c := *d.callers[role]
	c.Origin = OriginREST
	return &c
}

func TestContainerActions(t *testing.T) {
	autoRemove := "false\n"
	d := newDockerHost(t, func(command string) ran {
		if strings.HasPrefix(command, "docker inspect") {
			return ran{stdout: autoRemove}
		}
		return ran{stdout: webID + "\n"}
	})
	req := &ContainerActionRequest{HostTarget: d.target(), Container: webID}
	inspect := "docker inspect --type container --format {{.HostConfig.AutoRemove}} " + webID
	for _, tc := range []struct {
		op   *Op[ContainerActionRequest, ContainerActionResult]
		name string
		want []string
	}{
		{d.svc.StartContainer, "container.start", []string{"docker start " + webID}},
		{d.svc.RestartContainer, "container.restart", []string{"docker restart " + webID}},
		{d.svc.StopContainer, "container.stop", []string{inspect, "docker stop " + webID}},
	} {
		if _, err := tc.op.Do(t.Context(), d.rest("viewer"), req); KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s by a viewer: %v", tc.name, err)
		}
		if ran := d.ranCommands(); len(ran) != 0 {
			t.Errorf("%s by a viewer ran %v", tc.name, ran)
		}
		// The state is the one collected afterwards.
		res, err := tc.op.Do(t.Context(), d.operator(), req)
		if err != nil || res.State != "exited" {
			t.Errorf("%s: %+v, %v", tc.name, res, err)
		}
		if ran := d.ranCommands(); !slices.Equal(ran, tc.want) {
			t.Errorf("%s ran %v", tc.name, ran)
		}
		if rows := d.rows(t, tc.name); len(rows) != 2 || !strings.Contains(rows[0].Meta, `"container":"web`) {
			t.Errorf("%s: rows %+v", tc.name, rows)
		}
	}

	autoRemove = "true\n"
	if _, err := d.svc.StopContainer.Do(t.Context(), d.operator(), req); KindOf(err) != apierror.CodeWouldDelete {
		t.Errorf("stop of a container made with --rm: %v", err)
	}
	if ran := d.ranCommands(); !slices.Equal(ran, []string{inspect}) {
		t.Errorf("ran %v", ran)
	}
	sure := *req
	sure.Delete = true
	if _, err := d.svc.StopContainer.Do(t.Context(), d.operator(), &sure); err != nil {
		t.Error(err)
	}
	if ran := d.ranCommands(); !slices.Equal(ran, []string{"docker stop " + webID}) {
		t.Errorf("ran %v", ran)
	}
}

func TestContainerActions_Refused(t *testing.T) {
	var answer ran
	d := newDockerHost(t, func(string) ran { return answer })
	start := func(id string) error {
		_, err := d.svc.StartContainer.Do(t.Context(), d.operator(), &ContainerActionRequest{HostTarget: d.target(), Container: id})
		return err
	}
	for id, want := range map[string]apierror.Code{
		"web": apierror.CodeInvalidArgument, "--help": apierror.CodeInvalidArgument, webID + "\n": apierror.CodeInvalidArgument,
		strings.Repeat("f", 64): apierror.CodeNotFound,
	} {
		if err := start(id); KindOf(err) != want {
			t.Errorf("%q: %v", id, err)
		}
	}
	if ran := d.ranCommands(); len(ran) != 0 {
		t.Errorf("ran %v", ran)
	}
	for _, tc := range []struct {
		answer ran
		code   apierror.Code
		text   string
	}{
		{ran{code: 1, stderr: "Error response from daemon: No such container: 00\nfailed to start containers: 00\n"}, apierror.CodeNotFound, "collect the containers again"},
		{ran{code: 1, stderr: "Error response from daemon: exec \"serve --token=hunter2-containers\": not found\nfailed to start containers: 00\n"}, apierror.CodeUpstream, "Error response from daemon: exec"},
		{ran{code: 126, stderr: "time=now level=warning\nError: port is taken\n"}, apierror.CodeUpstream, "Error: port is taken"},
		{ran{code: 127, stderr: "env: 'docker': No such file or directory\n"}, apierror.CodeUpstream, "No such file"},
		{ran{code: -1, stderr: "timed out after 120000 ms"}, apierror.CodeTimeout, "still not done"},
		{ran{code: 1}, apierror.CodeUpstream, "without a message"},
	} {
		answer = tc.answer
		if err := start(webID); KindOf(err) != tc.code || !strings.Contains(err.Error(), tc.text) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%+v: %v", tc.answer, err)
		}
	}
}

func TestRefreshHostContainers_Opened(t *testing.T) {
	d := newDockerHost(t, func(string) ran { return ran{} })
	refresh := func(c *Caller, opened bool) error {
		_, err := d.svc.RefreshHostContainers.Do(t.Context(), c, &ContainersRefreshRequest{HostTarget: d.target(), Opened: opened})
		return err
	}
	for _, step := range []struct {
		opened bool
		rows   int
	}{{true, 0}, {false, 1}} {
		if err := refresh(d.operator(), step.opened); err != nil {
			t.Fatal(err)
		}
		if rows := d.rows(t, "inventory.containers.refresh"); len(rows) != step.rows {
			t.Errorf("opened %v: %d rows", step.opened, len(rows))
		}
	}
}
