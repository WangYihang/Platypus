package ending

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const id = "0123456789abcdef"

// testHost is a host with an agent below its root, installed by root with the
// install command.
type testHost struct {
	*Ender
	root       string
	systemctls []string
	ended      bool
}

func (h *testHost) path(p string) string { return filepath.Join(h.root, filepath.FromSlash(p)) }

func (h *testHost) write(t *testing.T, content string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(h.path(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.path(p), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// files are all entries of the host but its folders with entries.
func (h *testHost) files(t *testing.T) (files []string) {
	t.Helper()
	err := filepath.WalkDir(h.root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		entries, _ := os.ReadDir(p)
		if !d.IsDir() || len(entries) == 0 {
			rel, _ := filepath.Rel(h.root, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func newTestHost(t *testing.T, sup supervisor) *testHost {
	t.Helper()
	h := &testHost{root: t.TempDir()}
	h.Ender = &Ender{
		Data:          h.path("root/.platypus/agent"),
		Program:       h.path("root/.platypus/agent/bin/platypus-agent"),
		StartArgs:     []string{"--detach"},
		HoldUpgrades:  func() (func(), bool) { return func() {}, true },
		DropUploads:   func() []string { return nil },
		FreezePlugins: func() {},
		CloseFiles:    func() {},
		End:           func() { h.ended = true },
	}
	h.host = host{
		home: h.path("root"), cronDir: h.path("etc/cron.d"), unitDir: h.path("etc/systemd/system"),
		supervisor: func(bool) supervisor { return sup },
		systemctl: func(args ...string) (string, error) {
			h.systemctls = append(h.systemctls, strings.Join(args, " "))
			if args[0] == "show" {
				return h.path("etc/systemd/system/platypus-agent.service") + "\n", nil
			}
			return "", nil
		},
		deleteService:   func() error { return nil },
		deleteAtRestart: func(string, []string) (string, error) { return "", errors.ErrUnsupported },
		exit:            func(int) {},
	}
	data, agentLog := "root/.platypus/agent/", "agent.log"
	if runtime.GOOS == "windows" {
		agentLog = "logs/agent.log"
	}
	h.write(t, "x", data+"active", data+"server", data+"agent.lock", data+agentLog, data+"server.tmp", data+"relay-hosts.json", data+"relay-hosts.json.new",
		data+id+"/client.key", data+id+"/client.crt", data+id+"/project_ca.crt", data+id+"/server_keys",
		data+"bin/platypus-agent", data+"bin/platypus-agent.bak", data+"bin/platypus-agent.123.new", data+"ssh/sshd.exe",
		data+"plugins/catalog.json", data+"plugins/publishers/k.pub", data+"plugins/uploads/u.json",
		data+"plugins/installed/a.b/1.0.0/plugin.yaml", data+"plugins/installed/a.b/1.0.0/a.wasm",
		data+"plugins/installed/a.b/1.0.0/a.wasm.minisig", data+"plugins/installed/a.b/state/kv/key",
		data+"plugins/quarantine/a.b/a.wasm")
	h.Lock, _ = os.Lstat(h.path(data + LockFile))
	h.write(t, "exec agent --detach", data+"reboot-command")
	h.write(t, job("exec agent --detach"), "etc/cron.d/platypus-agent")
	h.write(t, `{"schema":1,"token":"t","host_id":"h"}`, "root/.platypus/proof.json")
	return h
}

func job(command string) string {
	return "# Managed by Platypus — @reboot re-downloads the agent and starts it detached.\nSHELL=/bin/sh\n" +
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n@reboot root " + command + "\n"
}

func ask(action v2pb.AgentEndRequest_Action) *v2pb.AgentEndRequest {
	return &v2pb.AgentEndRequest{Action: action, HostId: "h"}
}

func left(r *v2pb.AgentEndReply, h *testHost) (out []string) {
	for _, l := range r.GetLeft() {
		rel, _ := filepath.Rel(h.root, l.GetPath())
		out = append(out, l.GetReason()+" "+filepath.ToSlash(rel))
	}
	slices.Sort(out)
	return out
}

func TestRemoveDeletesAllThatTheAgentMade(t *testing.T) {
	h := newTestHost(t, supervisor{})
	r := h.do(ask(v2pb.AgentEndRequest_ACTION_REMOVE))
	if r.GetError() != "" || len(r.GetLeft()) != 0 {
		t.Fatalf("answer %v", r)
	}
	// Until it ends, nothing starts it again.
	if Stopped(h.Data) == "" {
		t.Error("the agent could start again before it ended")
	}
	h.write(t, "x", "root/.platypus/agent/server") // written meanwhile
	h.Finish()
	if got, want := h.files(t), []string{"etc/cron.d", "root"}; !slices.Equal(got, want) {
		t.Errorf("still there: %q, want %q", got, want)
	}
}

func TestRemoveLeavesWhatIsNotTheAgents(t *testing.T) {
	h := newTestHost(t, supervisor{})
	data := "root/.platypus/agent/"
	h.write(t, "mine", data+"notes.txt", data+"plugins/uploads/notes", "home/secret/client.key", "usr/local/bin/platypus-agent")
	h.write(t, job("exec agent --detach")+"@daily root backup\n", "etc/cron.d/platypus-agent")
	h.write(t, "mine", "root/.platypus/proof.json")
	h.Program = h.path("usr/local/bin/platypus-agent")
	// The data directory is one that others use too.
	h.write(t, "mine", data+"client.key", data+"tls_ca.crt")
	want := []string{
		"not_ours root/.platypus/agent/client.key", "not_ours root/.platypus/agent/tls_ca.crt",
		"not_ours etc/cron.d/platypus-agent", "not_ours root/.platypus/agent/notes.txt",
		"not_ours root/.platypus/agent/plugins/uploads/notes",
		"not_ours root/.platypus/proof.json", "program usr/local/bin/platypus-agent",
	}
	stay := []string{
		"etc/cron.d/platypus-agent", "home/secret/client.key", data + "client.key", data + "tls_ca.crt", data + "notes.txt", data + "plugins/uploads/notes",
		"root/.platypus/proof.json", "usr/local/bin/platypus-agent",
	}
	if runtime.GOOS != "windows" {
		h.write(t, "mine", data+"logs/agent.log")
		want, stay = append(want, "not_ours "+data+"logs"), append(stay, data+"logs/agent.log")
		// Links in the places of the agent's own files and folders.
		for name, target := range map[string]string{"fedcba9876543210": "home/secret", "reboot-ca.crt": "home/secret/client.key"} {
			if err := os.Symlink(h.path(target), h.path(data+name)); err != nil {
				t.Fatal(err)
			}
			want, stay = append(want, "not_ours "+data+name), append(stay, data+name)
		}
	}
	slices.Sort(want)
	slices.Sort(stay)
	r := h.do(ask(v2pb.AgentEndRequest_ACTION_REMOVE))
	h.Finish()
	if got := left(r, h); !slices.Equal(got, want) {
		t.Errorf("named %q\nwant  %q", got, want)
	}
	got := h.files(t)
	slices.Sort(got)
	if !slices.Equal(got, stay) {
		t.Errorf("still there: %q\nwant         %q", got, stay)
	}
}

// documentedUnit is the one that docs/agent-link.md tells to write.
func documentedUnit(t *testing.T, program string) string {
	t.Helper()
	doc, err := os.ReadFile("../../../docs/agent-link.md")
	if err != nil {
		t.Fatal(err)
	}
	_, unit, _ := strings.Cut(string(doc), "```ini\n")
	unit, _, _ = strings.Cut(unit, "```")
	return strings.Replace(unit, "/root/.platypus/agent/bin/platypus-agent", program, 1)
}

func TestOurUnit(t *testing.T) {
	h := newTestHost(t, supervisor{})
	unit := documentedUnit(t, h.Program)
	for content, want := range map[string]bool{
		unit: true,
		strings.Replace(unit, "Environment=", "User=alice\nEnvironment=", 1):      true,
		strings.Replace(unit, "Restart=", "ExecStartPost=/bin/mine\nRestart=", 1): false,
		documentedUnit(t, "/other/platypus-agent"):                                false,
	} {
		if got := h.ourUnit(content); got != want {
			t.Errorf("ours %v, want %v:\n%s", got, want, content)
		}
	}
}

// Two agents of root, the other with a data directory of its own, which wrote
// the job and the proof last.
func TestRemoveKeepsAnotherAgent(t *testing.T) {
	h := newTestHost(t, supervisor{})
	h.write(t, "other", "srv/agent/active", "srv/agent/agent.lock", "srv/agent/"+id+"/client.key", "srv/agent/bin/platypus-agent")
	h.write(t, "exec agent --data-dir /srv/agent --detach", "srv/agent/reboot-command")
	h.write(t, job("exec agent --data-dir /srv/agent --detach"), "etc/cron.d/platypus-agent")
	h.write(t, `{"schema":1,"token":"t","host_id":"other"}`, "root/.platypus/proof.json")
	r := h.do(ask(v2pb.AgentEndRequest_ACTION_REMOVE))
	h.Finish()
	if got, want := left(r, h), []string{"not_ours etc/cron.d/platypus-agent", "not_ours root/.platypus/proof.json"}; !slices.Equal(got, want) {
		t.Errorf("named %q, want %q", got, want)
	}
	want := []string{
		"etc/cron.d/platypus-agent", "root/.platypus/proof.json", "srv/agent/" + id + "/client.key",
		"srv/agent/active", "srv/agent/agent.lock", "srv/agent/bin/platypus-agent", "srv/agent/reboot-command",
	}
	if got := h.files(t); !slices.Equal(got, want) {
		t.Errorf("still there: %q\nwant         %q", got, want)
	}
}

func TestRemoveOfAUnit(t *testing.T) {
	h := newTestHost(t, supervisor{kind: kindSystemd, name: "platypus-agent.service", ours: true})
	h.write(t, documentedUnit(t, h.Program), "etc/systemd/system/platypus-agent.service")
	r := h.do(ask(v2pb.AgentEndRequest_ACTION_REMOVE))
	h.Finish()
	if len(r.GetLeft()) != 0 || r.GetSupervisor() != nil {
		t.Errorf("answer %v", r)
	}
	if _, err := os.Stat(h.path("etc/systemd/system/platypus-agent.service")); err == nil {
		t.Error("the unit is still there")
	}
	want := []string{
		"disable platypus-agent.service", "show --property=FragmentPath --value platypus-agent.service",
		"daemon-reload", "stop --no-block platypus-agent.service",
	}
	if !slices.Equal(h.systemctls, want) {
		t.Errorf("systemctl %q, want %q", h.systemctls, want)
	}
}

func TestStop(t *testing.T) {
	for name, tc := range map[string]struct {
		sup     supervisor
		err     string
		stopped bool
		start   string
	}{
		"nobody starts it": {stopped: true, start: "platypus-agent' --detach"},
		"own unit":         {sup: supervisor{kind: kindSystemd, name: "a.service", ours: true}, start: "systemctl enable --now 'a.service'"},
		"foreign unit":     {sup: supervisor{kind: kindSystemd, name: "a.service"}, err: "supervised"},
		"container":        {sup: supervisor{kind: kindContainer}, err: "supervised"},
		"windows service":  {sup: supervisor{kind: kindService, ours: true}, stopped: true, start: "; Start-Service platypus-agent"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHost(t, tc.sup)
			before := h.files(t)
			r := h.do(ask(v2pb.AgentEndRequest_ACTION_STOP))
			h2 := h.files(t)
			if r.GetError() != tc.err || (Stopped(h.Data) != "") != tc.stopped || !strings.HasSuffix(r.GetStartCommand(), tc.start) {
				t.Fatalf("answer %v, stopped %q", r, Stopped(h.Data))
			}
			if tc.err != "" && (h.Begun() || r.GetSupervisor().GetKind() != tc.sup.kind || !slices.Equal(before, h2)) {
				t.Errorf("a refused stop changed something: %v", r)
			}
			if err := Start(h.Data); err != nil || Stopped(h.Data) != "" {
				t.Errorf("cannot start again: %v", err)
			}
		})
	}
}

// Somebody who may write around the data directory put a link to that of
// another agent there, or another directory with a link in it.
func TestAnotherDataDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link takes a privilege there")
	}
	for name, action := range map[string]v2pb.AgentEndRequest_Action{
		"stop": v2pb.AgentEndRequest_ACTION_STOP, "remove": v2pb.AgentEndRequest_ACTION_REMOVE,
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHost(t, supervisor{})
			h.DropUploads = func() []string { t.Error("reads the uploads of another directory"); return nil }
			h.write(t, "other", "srv/agent/active", "srv/agent/agent.lock", "srv/agent/precious")
			if err := errors.Join(os.Rename(h.Data, h.Data+".mine"), os.Symlink(h.path("srv/agent"), h.Data),
				os.Symlink(h.path("srv/agent/precious"), h.path("srv/agent/stopped"))); err != nil {
				t.Fatal(err)
			}
			r := h.do(ask(action))
			h.Finish()
			if name == "stop" && r.GetError() != "failed" || name == "remove" && !slices.Equal(left(r, h), []string{"failed root/.platypus/agent", "not_ours etc/cron.d/platypus-agent"}) {
				t.Errorf("answer %v", r)
			}
			for _, p := range []string{"active", "agent.lock", "precious"} {
				if b, _ := os.ReadFile(h.path("srv/agent/" + p)); string(b) != "other" {
					t.Errorf("%s of the other agent is now %q", p, b)
				}
			}
		})
	}
}

// The agent answers, waits until the server closed the stream, and ends. A
// running upgrade refuses it.
func TestHandle(t *testing.T) {
	h := newTestHost(t, supervisor{})
	ask := func() (*v2pb.AgentEndReply, func()) {
		server, stream := net.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- h.Handle(t.Context(), stream, &v2pb.AgentEndRequest{Action: v2pb.AgentEndRequest_ACTION_STOP})
		}()
		r := &v2pb.AgentEndReply{}
		if err := link.ReadFrame(server, r); err != nil {
			t.Fatal(err)
		}
		return r, func() {
			_ = server.Close()
			if err := <-done; err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Error(err)
			}
		}
	}
	h.HoldUpgrades = func() (func(), bool) { return nil, false }
	r, end := ask()
	if end(); r.GetError() != "busy" || h.Begun() || h.ended {
		t.Fatalf("during an upgrade: %v", r)
	}
	h.HoldUpgrades = func() (func(), bool) { return func() {}, true }
	r, end = ask()
	if r.GetError() != "" || !h.Begun() {
		t.Fatalf("answer %v", r)
	}
	if end(); !h.ended {
		t.Error("the agent goes on")
	}
}

// Only a unit whose main process is the agent is the agent's own.
func TestRunBy(t *testing.T) {
	for name, tc := range map[string]struct {
		main, ppid  int
		detached    bool
		yes, itself bool
	}{
		"the agent":                       {main: 7, ppid: 1, yes: true, itself: true},
		"the agent, in the background":    {main: 7, ppid: 1, detached: true, yes: true, itself: true},
		"its parent, such as supervisord": {main: 5, ppid: 5, yes: true},
		"cron":                            {main: 5, ppid: 6},
		"cron, in the background":         {main: 5, ppid: 1, detached: true},
		"cannot ask":                      {main: -1, ppid: 1, yes: true},
		"cannot ask, in the background":   {main: -1, ppid: 1, detached: true},
		"left behind by a script":         {main: 0, ppid: 1},
	} {
		if yes, itself := runBy(tc.main, 7, tc.ppid, tc.detached); yes != tc.yes || itself != tc.itself {
			t.Errorf("%s: %v %v, want %v %v", name, yes, itself, tc.yes, tc.itself)
		}
	}
}

func TestUnitOf(t *testing.T) {
	for cgroup, want := range map[string]string{
		"0::/system.slice/platypus-agent.service\n":                                                     "platypus-agent.service",
		"12:cpu:/docker/ab\n1:name=systemd:/docker/ab/system.slice/a.service/sub\n":                     "a.service",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/a.service\n":                        "a.service user",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/x.scope\n":                          "",
		"0::/user.slice/user-0.slice/session-1.scope\n":                                                 "",
		"0::/kubepods.slice/kubepods-pod1.slice/cri-containerd-" + strings.Repeat("a", 64) + ".scope\n": "",
	} {
		unit, ofUser := unitOf(cgroup)
		if ofUser {
			unit += " user"
		}
		if unit != want {
			t.Errorf("unit of %q: %q, want %q", cgroup, unit, want)
		}
	}
}

func TestHoldsOneProgram(t *testing.T) {
	for name, want := range map[string]bool{
		"docker": true, "podman": true, "kubepods": true, "oci": true,
		"": false, "lxc": false, "lxc-libvirt": false, "systemd-nspawn": false, "openvz": false, "wsl": false,
	} {
		if got := holdsOneProgram(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}
