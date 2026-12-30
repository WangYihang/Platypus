//go:build linux

package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAgent puts a platypus-agent into a new directory that writes its
// arguments and its token to the returned file, and exits with code.
func fakeAgent(t *testing.T, code string) (bin, said string) {
	t.Helper()
	bin, said = t.TempDir(), filepath.Join(t.TempDir(), "said")
	script := "#!/bin/sh\nprintf 'args=%s\\ntoken=%s\\n' \"$*\" \"$PLATYPUS_INSTALL_TOKEN\" >'" + said + "'\nexit " + code + "\n"
	for _, name := range []string{"platypus-agent", "platypus-agent.exe"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil { //nolint:gosec // a program
			t.Fatal(err)
		}
	}
	return bin, said
}

// The agent gets the token of a bundle in the environment. Its arguments have
// only the key of the server.
func TestBundleCommand_TokenIsNoArgument(t *testing.T) {
	caCert, caKey, caPEM := makeTestCA(t)
	leaf := leafUnder(t, caCert, caKey, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	srv := serveBytes(t, leaf, "pinst_abc")
	broken := serveBytes(t, impostorLeaf(t, time.Now().Add(time.Hour)), "pinst_abc")
	for _, tool := range installDownloaders {
		if _, err := exec.LookPath(tool.name); err != nil {
			t.Logf("skip %s: not installed", tool.name)
			continue
		}
		bin, said := fakeAgent(t, "7")
		run := func(url string, opts renderOpts) (string, int) {
			_ = os.Remove(said)
			opts.asBundle, opts.serverKey = true, "-key_1"
			cmd := exec.Command("sh", "-c", tool.render(url, opts))
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
			out, _ := cmd.CombinedOutput()
			got, _ := os.ReadFile(said) //nolint:gosec // written above
			t.Logf("%s: %s", tool.name, out)
			return string(got), cmd.ProcessState.ExitCode()
		}
		if got, code := run(srv.URL, renderOpts{insecure: true}); got != "args=--server-key=-key_1\ntoken=pinst_abc\n" || code != 7 {
			t.Errorf("%s: the agent got %q, exit code %d", tool.name, got, code)
		}
		// Without the token no agent starts, and the command says that it failed.
		if got, code := run(broken.URL, renderOpts{caPEM: caPEM}); got != "" || code == 0 {
			t.Errorf("%s: after a failed download the agent got %q, exit code %d", tool.name, got, code)
		}
	}
}

// The command ends a session of its own, but what it does in there is checked
// too: the token is gone after the agent.
func TestPS1Bundle_ClearsTheToken(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("no pwsh on this host")
	}
	bin, said := fakeAgent(t, "0")
	body, _, _ := strings.Cut(ps1Bundle("'pinst_abc'", renderOpts{}), "exit (")
	cmd := exec.Command(pwsh, "-NoProfile", "-Command", body+"; Write-Output left=[$env:PLATYPUS_INSTALL_TOKEN]")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	got, _ := os.ReadFile(said) //nolint:gosec // written above
	if err != nil || strings.TrimSpace(string(out)) != "left=[]" || string(got) != "args=\ntoken=pinst_abc\n" {
		t.Errorf("%v: %s; the agent got %q", err, out, got)
	}
}
