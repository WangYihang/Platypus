package operations

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func pubLine(t *testing.T, key any, comment string) (line, fingerprint string) {
	t.Helper()
	pub, err := ssh.NewPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " " + comment, ssh.FingerprintSHA256(pub)
}

func newKeyLine(t *testing.T, comment string) (line, fingerprint string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pubLine(t, pub, comment)
}

// keyHosts is project A with three Linux hosts that answer what a test says.
type keyHosts struct {
	*fixture
	hosts []*storage.Host

	mu sync.Mutex
	// says is what the script writes on an agent, asked its arguments.
	says  map[string]string
	exit  map[string]int32
	asked map[string][]string
	// asking, if set, runs before an agent answers.
	asking func()
	// left are the files that have the key after all.
	left []SSHKeyFile
	// uncollected says that nobody looked.
	uncollected bool
}

func newKeyHosts(t *testing.T) *keyHosts {
	t.Helper()
	f := &keyHosts{fixture: newFixtureOn(t, storagetest.OpenDB(t)), says: map[string]string{}, exit: map[string]int32{}, asked: map[string][]string{}}
	f.hosts = threeHosts(t, f.fixture)
	if err := f.db.Hosts().Approve(context.Background(), f.hosts[2].ID, "u-a-admin", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	f.svc = newBulkServer(f.db, fakeAgents(t, func(agent string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked[agent] = req.GetExec().GetArgs()[4:]
		if f.asking != nil {
			f.asking()
		}
		return execReply(f.exit[agent], f.says[agent])
	}, agentsOf(f.hosts)...), "s/1", "").svc
	f.svc.bulk.sshKeysNow = func(context.Context, *storage.Host, []string) ([]SSHKeyFile, bool) { return f.left, !f.uncollected }
	return f
}

// done waits for the end of a task and returns it with its hosts.
func (f *keyHosts) done(t *testing.T, v *BulkTaskView, err error) (*BulkTaskView, []BulkTaskHostView) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := f.svc.bulk.wait(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if v, err = f.svc.bulkTaskNow(ctx, storage.AllHosts(), v.ID); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.ListBulkTaskHosts.Do(ctx, f.callers["operator"], &ListBulkTaskHostsRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: v.ID}})
	if err != nil {
		t.Fatal(err)
	}
	return v, page.Hosts
}

func (f *keyHosts) all() BulkRequest { return BulkRequest{Project: "A", Agents: agentsOf(f.hosts)} }

func TestRemoveSSHKeysAndRestore(t *testing.T) {
	f := newKeyHosts(t)
	ctx, as := t.Context(), f.callers["operator"]
	_, fp := newKeyLine(t, "alice@laptop")
	sum, err := fingerprintHex(fp)
	if err != nil {
		t.Fatal(err)
	}
	a, b, last := f.hosts[0].AgentID, f.hosts[1].AgentID, f.hosts[2].AgentID
	f.says[a] = "unseen\tauthorizedkeyscommand\nlast\tada\n" +
		"file\tada\t/home/ada/.ssh/authorized_keys\t2\t/home/ada/.ssh/.copy~\tabc\n" +
		"failed\tnot_writable\tbo\t/home/bo/.ssh/authorized_keys\tRead-only file system\n"
	f.says[last] = "ask\troot\t/root/.ssh/authorized_keys\tno_admin\n"
	v, err := f.svc.RemoveSSHKeys.Do(ctx, as, &RemoveSSHKeysRequest{BulkRequest: f.all(), Fingerprints: []string{fp, strings.TrimPrefix(fp, "SHA256:")}})
	task, hosts := f.done(t, v, err)
	if task.Title != fp || !slices.Equal(f.asked[a], []string{"remove", "ask", sum}) {
		t.Errorf("title %q, asked %q", task.Title, f.asked[a])
	}
	got := hosts[0]
	if got.State != storage.BulkFailed || got.Code != "not_writable" || !strings.HasSuffix(got.Error, "Read-only file system") ||
		!slices.Equal(got.SSHKeys.LastKey, []string{"ada"}) || !slices.Equal(got.SSHKeys.Unseen, []string{"authorizedkeyscommand"}) ||
		got.SSHKeys.Files[0] != (SSHKeyFile{User: "ada", Path: "/home/ada/.ssh/authorized_keys", State: "changed", Keys: 2, Copy: "/home/ada/.ssh/.copy~", SHA256: "abc"}) {
		t.Errorf("host %+v %+v", got, got.SSHKeys)
	}
	if hosts[1].State != storage.BulkSucceeded || hosts[2].Code != "needs_approval" || !strings.HasPrefix(hosts[2].Error, "nobody who can become root") || task.Codes["needs_approval"] != 1 {
		t.Errorf("hosts %+v, codes %v", hosts, task.Codes)
	}

	// With the word that it may be the last way in.
	f.says[last], f.uncollected = "", true
	one := f.all()
	one.Agents = []string{last}
	v, err = f.svc.RemoveSSHKeys.Do(ctx, as, &RemoveSSHKeysRequest{BulkRequest: one, Fingerprints: []string{fp}, LastWayIn: true})
	if _, hosts = f.done(t, v, err); hosts[0].State != storage.BulkSucceeded || !hosts[0].SSHKeys.Unchecked || f.asked[last][1] != "always" {
		t.Errorf("host %+v, asked %q", hosts[0], f.asked[last])
	}

	// Only the file that was replaced goes back, also on a host that failed.
	delete(f.asked, b)
	f.says[a] = "failed\tchanged_since\tada\t/home/ada/.ssh/authorized_keys\n"
	v, err = f.svc.RestoreBulkTask.Do(ctx, as, &RestoreBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}})
	back, hosts := f.done(t, v, err)
	want := []string{"restore", "ada", "/home/ada/.ssh/authorized_keys", "/home/ada/.ssh/.copy~", "abc"}
	if len(hosts) != 1 || hosts[0].Code != "changed_since" || !slices.Equal(f.asked[a], want) || f.asked[b] != nil {
		t.Errorf("hosts %+v, asked %q", hosts, f.asked)
	}
	f.says[a] = ""
	v, err = f.svc.RetryBulkTask.Do(ctx, as, &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: back.ID}})
	if _, hosts = f.done(t, v, err); len(hosts) != 1 || !slices.Equal(f.asked[a], want) {
		t.Errorf("retry: hosts %+v, asked %q", hosts, f.asked[a])
	}
}

// A key that is still there after all did not go, whatever the script says.
func TestSSHKeyStillThere(t *testing.T) {
	f := newKeyHosts(t)
	_, fp := newKeyLine(t, "")
	f.left = []SSHKeyFile{{User: "ada", Path: "/srv/keys/ada", State: "left"}}
	f.exit[f.hosts[1].AgentID] = 77
	v, err := f.svc.RemoveSSHKeys.Do(t.Context(), f.callers["operator"], &RemoveSSHKeysRequest{BulkRequest: f.all(), Fingerprints: []string{fp}})
	_, hosts := f.done(t, v, err)
	if hosts[0].Code != "still_there" || hosts[0].SSHKeys.Files[0] != f.left[0] || hosts[1].Code != bulkCodeNotRoot {
		t.Errorf("hosts %+v", hosts)
	}
}

func TestAddSSHKeys(t *testing.T) {
	f := newKeyHosts(t)
	ctx, as := t.Context(), f.callers["operator"]
	line, fp := newKeyLine(t, "wei@thinkpad")
	v, err := f.svc.AddSSHKeys.Do(ctx, as, &AddSSHKeysRequest{BulkRequest: f.all(), User: "deploy", Keys: []string{"  " + line + "\n", "", line}})
	task, hosts := f.done(t, v, err)
	if task.Title != "wei@thinkpad" || !slices.Equal(f.asked[hosts[0].AgentID], []string{"add", "deploy", line}) || !strings.Contains(string(task.Request), fp) {
		t.Errorf("task %+v, asked %q", task, f.asked[hosts[0].AgentID])
	}

	small, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	weak, _ := pubLine(t, &small.PublicKey, "old")
	for name, c := range map[string]struct {
		as, user, key string
		want          apierror.Code
	}{
		"viewer":   {"viewer", "deploy", line, apierror.CodeForbidden},
		"private":  {"operator", "deploy", "-----BEGIN OPENSSH PRIVATE KEY-----", apierror.CodeInvalidArgument},
		"options":  {"operator", "deploy", `command="x" ` + line, apierror.CodeInvalidArgument},
		"weak":     {"operator", "deploy", weak, apierror.CodeInvalidArgument},
		"two":      {"operator", "deploy", line + "\n" + line, apierror.CodeInvalidArgument},
		"tab":      {"operator", "deploy", line + "\tx", apierror.CodeInvalidArgument},
		"empty":    {"operator", "deploy", " ", apierror.CodeInvalidArgument},
		"a uid":    {"operator", "1000", line, apierror.CodeInvalidArgument},
		"an entry": {"operator", "a:b", line, apierror.CodeInvalidArgument},
		"a flag":   {"operator", "-c", line, apierror.CodeInvalidArgument},
	} {
		if _, err := f.svc.AddSSHKeys.Do(ctx, f.callers[c.as], &AddSSHKeysRequest{BulkRequest: f.all(), User: c.user, Keys: []string{c.key}}); KindOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	if _, err := f.svc.RestoreBulkTask.Do(ctx, as, &RestoreBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("restore without a copy: %v", err)
	}
	if _, err := f.svc.RemoveSSHKeys.Do(ctx, as, &RemoveSSHKeysRequest{BulkRequest: f.all(), Fingerprints: []string{"SHA256:$(id)"}}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("not a fingerprint: %v", err)
	}
}

// Access that ends while a task runs ends the task before the next host.
func TestSSHKeyTaskStopsAtTheEndOfAccess(t *testing.T) {
	f := newKeyHosts(t)
	as := f.callers["operator"]
	f.asking = func() {
		m := storage.Membership{ProjectID: "A", Role: user.RoleOperator, EndsAt: time.Now().Add(-time.Second)}
		if err := f.db.Projects().SetMemberKeepAdmin(context.Background(), as.UserID, m, "projects:settings"); err != nil {
			t.Error(err)
		}
	}
	_, fp := newKeyLine(t, "alice@laptop")
	to := f.all()
	to.MaxConcurrency = 1
	v, err := f.svc.RemoveSSHKeys.Do(t.Context(), as, &RemoveSSHKeysRequest{BulkRequest: to, Fingerprints: []string{fp}})
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for _, h := range ended(t, f.db, v.ID) {
		if h.State == storage.BulkCancelled && h.Code == bulkCodeForbidden {
			refused++
		}
	}
	if len(f.asked) != 1 || refused != 2 {
		t.Errorf("%d hosts were asked and %d refused, want 1 and 2", len(f.asked), refused)
	}
}
