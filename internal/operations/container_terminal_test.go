package operations

import (
	"io"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestOpenTerminal_Container(t *testing.T) {
	d := newDockerHost(t, func(string) ran { return ran{} })
	open := func(c *Caller, container string) (*Terminal, error) {
		return d.svc.OpenTerminal.Do(t.Context(), c, &TerminalRequest{HostTarget: d.target(), Container: container})
	}
	if _, err := open(d.rest("viewer"), webID); !Refused(err) {
		t.Errorf("a viewer got %v", err)
	}
	for container, want := range map[string]apierror.Code{
		strings.Repeat("9", 64): apierror.CodeNotFound,
		"nope":                  apierror.CodeNotFound,
		"--privileged":          apierror.CodeNotFound,
	} {
		if _, err := open(d.operator(), container); KindOf(err) != want {
			t.Errorf("%s: %v, want %s", container, err, want)
		}
	}

	// The list has it as web000; the collection for the name finds "web".
	term, err := open(d.operator(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if term.Container.ID != webID || !slices.Equal(term.Shells, []string{"bash", "sh"}) {
		t.Errorf("terminal %+v with %v", term.Container, term.Shells)
	}
	term.Started("/bin/sh")
	term.Closed("", nil)
	for _, action := range []string{"shell.open", "shell.close"} {
		if rows := d.rows(t, action); len(rows) == 0 || !strings.Contains(rows[0].Meta, `"container":"web"`) || !strings.Contains(rows[0].Meta, webID) {
			t.Errorf("%s does not say which container: %+v", action, rows)
		}
	}
}

func TestContainerShellCommands(t *testing.T) {
	for _, tc := range []struct{ runtime, keys string }{
		{"docker", `--detach-keys=ctrl-\,ctrl-^,ctrl-\`},
		{"podman", "--detach-keys="},
	} {
		got := make(chan *v2pb.ProcessOpenRequest, 2)
		sess := fakeStreamSession(t, func(hdr *v2pb.StreamHeader, _ io.ReadWriteCloser) {
			var req v2pb.ProcessOpenRequest
			if err := proto.Unmarshal(hdr.Metadata, &req); err != nil {
				t.Error(err)
			}
			got <- &req
		})
		term := &Terminal{Host: &storage.Host{}, Shells: []string{"bash", "sh"}, Container: &storage.Container{Runtime: tc.runtime, ID: webID}, sess: sess, as: authz.AsAgent()}
		if _, err := term.OpenContainerShell(t.Context(), 80, 24); err != nil {
			t.Fatal(err)
		}
		req := <-got
		want := append(slices.Clone(containerEnv), tc.runtime, "exec", "--interactive", "--tty", "--env", "TERM=xterm-256color", tc.keys,
			webID, "sh", "-c", containerShellScript, "sh", "bash", "sh")
		if !req.Pty || req.Cols != 80 || req.Rows != 24 || req.Command != "/usr/bin/env" || !slices.Equal(req.Args, want) {
			t.Errorf("the shell is %v, want %q", req, want)
		}
		if _, err := term.OpenContainerGuard(t.Context(), "17"); err != nil {
			t.Fatal(err)
		}
		req = <-got
		want = append(slices.Clone(containerEnv), tc.runtime, "exec", "--interactive", webID, "sh", "-c", containerGuardScript, "sh", "17")
		if req.Pty || !slices.Equal(req.Args, want) {
			t.Errorf("the guard is %v, want %q", req, want)
		}
	}
}

// What Docker 29 and Podman 4.9 print.
func TestContainerRefusal(t *testing.T) {
	for printed, want := range map[string]string{
		"": ContainerHasNotThat,
		"OCI runtime exec failed: exec failed: unable to start container process: exec: \"sh\": executable file not found in $PATH\r\n":                 ContainerHasNoShell,
		"Error: crun: executable file `sh` not found in $PATH: No such file or directory: OCI runtime attempted to invoke a command that was not found": ContainerHasNoShell,
		"Error response from daemon: container " + webID + " is not running":                                                                            ContainerDoesNotRun,
		"Error response from daemon: Container " + webID + " is paused, unpause the container before exec":                                              ContainerDoesNotRun,
		"Error: can only create exec sessions on running containers: container state improper":                                                          ContainerDoesNotRun,
		"Error response from daemon: No such container: " + webID:                                                                                       ContainerIsGone,
		"Error: no container with name or ID \"" + webID + "\" found: no such container":                                                                ContainerIsGone,
	} {
		if got := (&Terminal{}).ContainerRefusal(printed); got != want {
			t.Errorf("%q\n is %q, want %q", printed, got, want)
		}
	}
}
