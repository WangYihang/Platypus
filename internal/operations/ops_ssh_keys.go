package operations

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// maxSSHKeys is how many keys one task adds or removes.
const maxSSHKeys = 20

// minRSABits is what an RSA key needs, as in the findings of the SSH audit.
const minRSABits = 2048

// AddSSHKeysRequest lets who holds the keys sign in as User on hosts.
type AddSSHKeysRequest struct {
	BulkRequest
	User string
	// Keys are lines of .pub files.
	Keys    []string
	RetryOf string
}

// RemoveSSHKeysRequest removes keys from every account of hosts.
type RemoveSSHKeysRequest struct {
	BulkRequest
	Fingerprints []string
	// LastWayIn removes them also where nobody can sign in by SSH afterwards.
	LastWayIn bool
	RetryOf   string
}

// RestoreSSHKeysRequest puts back what a task replaced.
type RestoreSSHKeysRequest struct {
	BulkTaskRequest
	// Agents, when given, are the only hosts of the task to restore.
	Agents  []string
	RetryOf string
}

func (s *Service) registerSSHKeys() {
	spec := func(name, action string, reach ReachRule, effect SideEffect) Spec {
		return Spec{
			Name: name, Action: authz.HostsExec, Reach: reach, SideEffect: effect, RateLimited: true,
			Audit: &AuditSpec{Category: storage.CategoryCommand, Action: action, Target: TargetProject},
		}
	}
	s.AddSSHKeys = define(s, spec("ssh_keys_add", "ssh_keys.add", ReachHost, Additive), s.addSSHKeys)
	s.RemoveSSHKeys = define(s, spec("ssh_keys_remove", "ssh_keys.remove", ReachHost, Destructive), s.removeSSHKeys)
	s.RestoreSSHKeys = define(s, spec("ssh_keys_restore", "ssh_keys.restore", ReachFiltered, Destructive), s.restoreSSHKeys)
}

// userName is one that means the same to every tool of the script.
var userName = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._@\\-]{0,255}\$?$`)

func (s *Service) addSSHKeys(ctx context.Context, c *Call, req *AddSSHKeysRequest) (*BulkTaskView, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	if !userName.MatchString(req.User) || strings.Trim(req.User, "0123456789") == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "user must be the name of an account")
	}
	task := sshKeyTask{User: req.User}
	for _, line := range req.Keys {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		key, name, err := newSSHKey(line)
		if err != nil {
			return nil, err
		}
		if fp := ssh.FingerprintSHA256(key); !slices.Contains(task.Fingerprints, fp) {
			task.Keys = append(task.Keys, strings.TrimSpace(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))+" "+name))
			task.Fingerprints, task.Names = append(task.Fingerprints, fp), append(task.Names, name)
		}
	}
	return s.startSSHKeyTask(ctx, c, &req.BulkRequest, &storage.BulkTask{Kind: bulkKindSSHKeyAdd, RetryOf: req.RetryOf}, task, linuxHosts(c, "only Linux hosts"))
}

// newSSHKey reads a line of a .pub file: a key and its comment.
func newSSHKey(line string) (ssh.PublicKey, string, error) {
	if strings.Contains(line, "PRIVATE KEY") {
		return nil, "", Errorf(apierror.CodeInvalidArgument, "this is a private key; use the .pub file, and replace the key pair")
	}
	key, name, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	switch {
	case err != nil || len(rest) > 0:
		return nil, "", Errorf(apierror.CodeInvalidArgument, "not a public SSH key: %q", TruncateForAudit(line, 40))
	case len(options) > 0:
		return nil, "", Errorf(apierror.CodeInvalidArgument, "a key with options, such as from=, cannot be added here")
	case strings.Contains(key.Type(), "-cert-"):
		return nil, "", Errorf(apierror.CodeInvalidArgument, "this is a certificate, not a key")
	case strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }):
		return nil, "", Errorf(apierror.CodeInvalidArgument, "the comment of the key has characters that cannot be shown")
	}
	if bits, weak := weakSSHKey(key); weak {
		return nil, "", Errorf(apierror.CodeInvalidArgument, "%s with %d bits is too weak; use ed25519, or RSA with %d bits or more", key.Type(), bits, minRSABits)
	}
	return key, name, nil
}

func weakSSHKey(key ssh.PublicKey) (int, bool) {
	var rsa struct {
		Type string
		E, N []byte
	}
	switch key.Type() {
	case ssh.InsecureKeyAlgoDSA: //nolint:staticcheck // refused
		return 1024, true
	case ssh.KeyAlgoRSA:
		if ssh.Unmarshal(key.Marshal(), &rsa) != nil {
			return 0, true
		}
		bits := len(strings.TrimLeft(string(rsa.N), "\x00")) * 8
		return bits, bits < minRSABits
	}
	return 0, false
}

func (s *Service) removeSSHKeys(ctx context.Context, c *Call, req *RemoveSSHKeysRequest) (*BulkTaskView, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	c.setMeta("last_way_in", req.LastWayIn)
	task := sshKeyTask{LastWayIn: req.LastWayIn}
	for _, given := range req.Fingerprints {
		fp := sshFingerprint(given)
		if _, err := fingerprintHex(fp); err != nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "not a SHA256 fingerprint: %q", TruncateForAudit(given, 60))
		}
		if slices.Contains(task.Fingerprints, fp) {
			continue
		}
		known, _, err := s.db.SSHAudits().Keys(ctx, c.visible(), storage.SSHKeyFilter{ProjectID: c.Resource.ProjectID, Fingerprint: fp}, storage.PageOpts{Limit: 1})
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "look up SSH key", Err: err}
		}
		name := ""
		if len(known) > 0 {
			name = known[0].Comment
		}
		task.Fingerprints, task.Names = append(task.Fingerprints, fp), append(task.Names, name)
	}
	return s.startSSHKeyTask(ctx, c, &req.BulkRequest, &storage.BulkTask{Kind: bulkKindSSHKeyRemove, RetryOf: req.RetryOf}, task, linuxHosts(c, "only Linux hosts"))
}

// fingerprintHex is a fingerprint as sha256sum prints it.
func fingerprintHex(fp string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(fp, "SHA256:"))
	if err == nil && len(raw) != 32 {
		err = base64.CorruptInputError(0)
	}
	return hex.EncodeToString(raw), err
}

func (s *Service) restoreSSHKeys(ctx context.Context, c *Call, req *RestoreSSHKeysRequest) (*BulkTaskView, error) {
	of, reach := c.Object.(*storage.BulkTask), c.visible()
	c.setTarget("bulk_task", of.ID, of.Kind)
	var task sshKeyTask
	switch {
	case of.Kind != bulkKindSSHKeyAdd && of.Kind != bulkKindSSHKeyRemove:
		return nil, Errorf(apierror.CodeInvalidArgument, "the task did not change SSH keys")
	case of.FinishedAt == 0:
		return nil, Errorf(apierror.CodeConflict, "the task is still running")
	case json.Unmarshal([]byte(of.Request), &task) != nil:
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read")
	}
	rows, err := s.db.BulkTasks().Hosts(ctx, reach, of.ID, storage.BulkHostFilter{})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read bulk task", Err: err}
	}
	var hosts []*storage.BulkTaskHost
	for _, h := range rows {
		if len(restorable(h)) > 0 && (req.Agents == nil || slices.Contains(req.Agents, h.AgentID)) {
			hosts = append(hosts, &storage.BulkTaskHost{HostID: h.HostID, AgentID: h.AgentID, Hostname: h.Hostname})
		}
	}
	if len(hosts) == 0 {
		return nil, Errorf(apierror.CodeConflict, "the task replaced no file, so there is none to restore")
	}
	task = sshKeyTask{Of: of.ID, OfKind: of.Kind, Fingerprints: task.Fingerprints, Names: task.Names}
	return s.startSSHKeyTask(ctx, c, &BulkRequest{Selector: of.Selector, MaxConcurrency: of.MaxConcurrency},
		&storage.BulkTask{Kind: bulkKindSSHKeyRestore, RetryOf: req.RetryOf}, task, hosts)
}

func (s *Service) startSSHKeyTask(
	ctx context.Context, c *Call, req *BulkRequest, t *storage.BulkTask, task sshKeyTask, hosts []*storage.BulkTaskHost,
) (*BulkTaskView, error) {
	switch n := len(task.Fingerprints); {
	case n == 0:
		return nil, Errorf(apierror.CodeInvalidArgument, "no key given")
	case n > maxSSHKeys:
		return nil, Errorf(apierror.CodeInvalidArgument, "%d keys named; at most %d per call", n, maxSSHKeys)
	}
	c.setMeta("agents", len(hosts))
	c.setMeta("fingerprints", task.Fingerprints)
	c.setMeta("keys", task.Names)
	if task.User != "" {
		c.setMeta("user", task.User)
	}
	t.Title = task.title()
	return s.startStoredTask(ctx, c, req, t, task, hosts)
}

func (s *Service) retrySSHKeyTask(ctx context.Context, caller *Caller, t *storage.BulkTask, agents []string) (*BulkTaskView, error) {
	var task sshKeyTask
	if t.Request == "" || json.Unmarshal([]byte(t.Request), &task) != nil {
		return nil, Errorf(apierror.CodeConflict, "the stored request cannot be read; send it again")
	}
	to := BulkRequest{Project: t.ProjectID, Agents: agents, Selector: t.Selector, MaxConcurrency: t.MaxConcurrency}
	switch t.Kind {
	case bulkKindSSHKeyAdd:
		return s.AddSSHKeys.Do(ctx, caller, &AddSSHKeysRequest{BulkRequest: to, User: task.User, Keys: task.Keys, RetryOf: t.ID})
	case bulkKindSSHKeyRemove:
		return s.RemoveSSHKeys.Do(ctx, caller, &RemoveSSHKeysRequest{BulkRequest: to, Fingerprints: task.Fingerprints, LastWayIn: task.LastWayIn, RetryOf: t.ID})
	default:
		return s.RestoreSSHKeys.Do(ctx, caller, &RestoreSSHKeysRequest{BulkTaskRequest: BulkTaskRequest{Project: t.ProjectID, ID: task.Of}, Agents: agents, RetryOf: t.ID})
	}
}
