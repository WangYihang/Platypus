package operations

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The kinds of SSH key tasks. Their stored request is an sshKeyTask, a host's
// result an SSHKeyChanges.
const (
	bulkKindSSHKeyAdd     = "ssh_key_add"
	bulkKindSSHKeyRemove  = "ssh_key_remove"
	bulkKindSSHKeyRestore = "ssh_key_restore"
)

// Codes of a host in an SSH key task, besides those of ssh_keys.sh for a file.
const (
	bulkCodeStillThere = "still_there"
)

const (
	// sshKeysLimit is for hosts with thousands of accounts, each of which
	// sshd is asked about.
	sshKeysLimit = 5 * time.Minute
	// sshKeysCheckLimit is for reading the keys again.
	sshKeysCheckLimit = 2 * time.Minute
)

//go:embed ssh_keys.sh
var sshKeysScript string

// sshKeyTask is the stored request of an SSH key task.
type sshKeyTask struct {
	Fingerprints []string `json:"fingerprints"`
	// Names are the comments of the keys, "" for one that is not known.
	Names []string `json:"names"`
	// User and Keys are what to add.
	User string   `json:"user,omitempty"`
	Keys []string `json:"keys,omitempty"`
	// LastWayIn removes a key also if nobody can sign in afterwards.
	LastWayIn bool `json:"last_way_in,omitempty"`
	// Of is the task to undo, OfKind its kind.
	Of     string `json:"of,omitempty"`
	OfKind string `json:"of_kind,omitempty"`
}

func (t *sshKeyTask) title() string {
	names := make([]string, len(t.Names))
	for i, name := range t.Names {
		if names[i] = name; name == "" {
			names[i] = t.Fingerprints[i]
		}
	}
	return TruncateForAudit(strings.Join(names, ", "), 200)
}

// SSHKeyChanges is what an SSH key task came to on a host.
type SSHKeyChanges struct {
	Files []SSHKeyFile `json:"files,omitempty"`
	// LastKey are the users who have no key left.
	LastKey []string `json:"last_key,omitempty"`
	// Unseen are the settings by which sshd may take keys that nobody looked at:
	// authorizedkeyscommand, trustedusercakeys, and authorizedkeysfile where sshd
	// does not say what it is.
	Unseen []string `json:"unseen,omitempty"`
	// Unchecked says that the keys were not collected again after removing, so
	// that only the change itself says that they are gone.
	Unchecked bool `json:"unchecked,omitempty"`
}

// SSHKeyFile is a file with keys and what became of it.
type SSHKeyFile struct {
	User string `json:"user"`
	Path string `json:"path,omitempty"`
	// State is changed, there (the key was there already), waiting (for an
	// approval), left (the key is there after all) or failed.
	State string `json:"state" enums:"changed,there,waiting,left,failed"`
	// Keys is how many copies were added or removed.
	Keys int `json:"keys,omitempty"`
	// Copy is the old file, beside the new one.
	Copy string `json:"copy,omitempty"`
	// SHA256 is of the new file: only that one is replaced by the copy again.
	SHA256 string `json:"sha256,omitempty"`
	// Code says why it failed: no_user, no_key_file, not_writable or changed_since;
	// or of one that waits no_admin: only accounts that cannot become root could
	// sign in afterwards.
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

func sshKeyChangesOf(h *storage.BulkTaskHost) *SSHKeyChanges {
	var c SSHKeyChanges
	if h.Result == "" || json.Unmarshal([]byte(h.Result), &c) != nil {
		return nil
	}
	return &c
}

// restorable are the files of h that have a copy to go back to.
func restorable(h *storage.BulkTaskHost) []SSHKeyFile {
	var files []SSHKeyFile
	if c := sshKeyChangesOf(h); c != nil {
		for _, f := range c.Files {
			if f.Copy != "" {
				files = append(files, f)
			}
		}
	}
	return files
}

func (b *BulkTasks) sshKeyKind() bulkKind {
	return bulkKind{
		action: authz.HostsExec, category: storage.CategoryCommand,
		prepare: func(ctx context.Context, t *storage.BulkTask, _ string) (*bulkWork, error) {
			var task sshKeyTask
			if err := json.Unmarshal([]byte(t.Request), &task); err != nil {
				return nil, errors.New("bad SSH key request")
			}
			args, err := b.sshKeyArgs(ctx, t.Kind, &task)
			if err != nil {
				return nil, err
			}
			return &bulkWork{
				timeout: sshKeysLimit + sshKeysCheckLimit + time.Minute,
				run: func(ctx context.Context, h *storage.Host, as authz.HostUser, _ func(string)) bulkOutcome {
					return b.changeSSHKeys(ctx, h, as, args(h.ID), t.Kind == bulkKindSSHKeyRemove, task.Fingerprints)
				},
			}, nil
		},
	}
}

// sshKeyArgs are the arguments of ssh_keys.sh for each host.
func (b *BulkTasks) sshKeyArgs(ctx context.Context, kind string, task *sshKeyTask) (func(hostID string) []string, error) {
	args := []string{"remove", "ask"}
	switch kind {
	case bulkKindSSHKeyAdd:
		args = append([]string{"add", task.User}, task.Keys...)
	case bulkKindSSHKeyRemove:
		if task.LastWayIn {
			args[1] = "always"
		}
		for _, fp := range task.Fingerprints {
			sum, err := fingerprintHex(fp)
			if err != nil {
				return nil, err
			}
			args = append(args, sum)
		}
	case bulkKindSSHKeyRestore:
		rows, err := b.db.BulkTasks().Hosts(ctx, storage.AllHosts(), task.Of, storage.BulkHostFilter{})
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errNotNow, err)
		}
		of := map[string][]string{}
		for _, h := range rows {
			for _, f := range restorable(h) {
				of[h.HostID] = append(of[h.HostID], f.User, f.Path, f.Copy, f.SHA256)
			}
		}
		return func(hostID string) []string { return append([]string{"restore"}, of[hostID]...) }, nil
	}
	return func(string) []string { return args }, nil
}

// sshKeyFailures are the exit codes of ssh_keys.sh that have a meaning.
var sshKeyFailures = map[int32]bulkOutcome{
	69: {code: bulkCodeUnsupported, err: "a tool is missing on the host"},
	75: {code: storage.BulkCodeBusy, err: "another task is changing SSH keys on the host"},
	77: {code: bulkCodeNotRoot, err: "the agent does not run as root, so it cannot change the keys of others"},
}

func (b *BulkTasks) changeSSHKeys(ctx context.Context, h *storage.Host, as authz.HostUser, args []string, removing bool, fingerprints []string) bulkOutcome {
	// It asks for its own text, to run parts of it as other users.
	ex, err := b.shell(ctx, as, h.AgentID, sshKeysLimit, append([]string{`script=$1; shift; eval "$script"`, "platypus-keys", sshKeysScript}, args...)...)
	var refused *agentRefusal
	switch {
	case errors.As(err, &refused):
		return updateFailed(bulkCodeAgentError, err.Error())
	case err != nil:
		return callFailed(h.AgentID, err)
	}
	wrote := strings.TrimSpace(string(ex.Stderr))
	if known, ok := sshKeyFailures[ex.ExitCode]; ok {
		return updateFailed(known.code, strings.TrimSpace(known.err+": "+wrote))
	}
	changes := parseSSHKeyChanges(string(ex.Stdout))
	out := bulkOutcome{state: storage.BulkSucceeded}
	if ex.ExitCode != 0 {
		out = updateFailed(bulkCodeExitNonzero, fmt.Sprintf("exit status %d: %s", ex.ExitCode, TruncateForAudit(wrote, 300)))
	}
	if len(changes.Files) == 0 || changes.Files[0].State != "waiting" {
		left, checked := b.sshKeysNow(ctx, h, fingerprints)
		if removing {
			changes.Unchecked = !checked
			changes.add(left)
		}
	}
	if out.state == storage.BulkSucceeded {
		out = changes.outcome()
	}
	if raw, err := json.Marshal(changes); err == nil {
		out.result = string(raw)
	}
	return out
}

// outcome is that of the first file that is not as it should be.
func (c *SSHKeyChanges) outcome() bulkOutcome {
	for _, f := range c.Files {
		switch f.State {
		case "waiting":
			who := "nobody"
			if f.Code != "" {
				who = "nobody who can become root"
			}
			return updateFailed(BulkInstallNeedsApproval, who+" could sign in by SSH afterwards; nothing was changed")
		case "left":
			return updateFailed(bulkCodeStillThere, "the key is still in "+f.Path)
		case "failed":
			return updateFailed(f.Code, strings.TrimSpace(f.User+" "+f.Path+": "+f.Error))
		}
	}
	return bulkOutcome{state: storage.BulkSucceeded}
}

// add adds the files of left that nothing is said of yet.
func (c *SSHKeyChanges) add(left []SSHKeyFile) {
	seen := map[string]bool{}
	for _, f := range c.Files {
		seen[f.Path] = f.State == "failed" || seen[f.Path]
	}
	for _, f := range left {
		if !seen[f.Path] {
			seen[f.Path] = true
			c.Files = append(c.Files, f)
		}
	}
}

// collectSSHKeys reads the keys of the host again, so that the inventory shows
// the change, and returns where the fingerprints are; false when the project
// does not collect them or the host did not answer.
func (b *BulkTasks) collectSSHKeys(ctx context.Context, h *storage.Host, fingerprints []string) ([]SSHKeyFile, bool) {
	pol, err := b.db.InventoryPolicies().Effective(ctx, h.ProjectID, h.ID)
	if err != nil || policyMode(pol) == storage.InventoryModeDisabled {
		return nil, false
	}
	cctx, cancel := context.WithTimeout(ctx, sshKeysCheckLimit)
	defer cancel()
	if err := inventory.Refresh(cctx, b.links, b.db, h, storage.InventoryKindSSHAudit, storage.InventoryTriggerManual); err != nil {
		log.Warn("SSH keys: collect the keys of host %s: %v", h.ID, err)
		return nil, false
	}
	var files []SSHKeyFile
	for _, fp := range fingerprints {
		keys, _, err := b.db.SSHAudits().Keys(ctx, storage.AllHosts(), storage.SSHKeyFilter{
			ProjectID: h.ProjectID, HostID: h.ID, Kind: storage.SSHKeyAuthorized, Fingerprint: fp,
		}, storage.PageOpts{Limit: 100})
		if err != nil {
			log.Warn("SSH keys: read the keys of host %s: %v", h.ID, err)
			return nil, false
		}
		for _, k := range keys {
			files = append(files, SSHKeyFile{User: k.User, Path: k.Path, State: "left"})
		}
	}
	return files, true
}

// parseSSHKeyChanges reads what ssh_keys.sh reports.
func parseSSHKeyChanges(out string) *SSHKeyChanges {
	c := &SSHKeyChanges{}
	for line := range strings.Lines(out) {
		f := append(strings.Split(strings.TrimRight(strings.ToValidUTF8(line, "?"), "\n"), "\t"), "", "", "", "", "")
		switch f[0] {
		case "file":
			n, _ := strconv.Atoi(f[3])
			c.Files = append(c.Files, SSHKeyFile{State: "changed", User: f[1], Path: f[2], Keys: n, Copy: f[4], SHA256: f[5]})
		case "there":
			c.Files = append(c.Files, SSHKeyFile{State: "there", User: f[1], Path: f[2]})
		case "ask":
			c.Files = append(c.Files, SSHKeyFile{State: "waiting", User: f[1], Path: f[2], Code: f[3]})
		case "failed":
			c.Files = append(c.Files, SSHKeyFile{State: "failed", Code: f[1], User: f[2], Path: f[3], Error: TruncateForAudit(f[4], 300)})
		case "last":
			c.LastKey = append(c.LastKey, f[1])
		case "unseen":
			c.Unseen = append(c.Unseen, f[1])
		}
	}
	return c
}
