package operations

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/apierror"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Scope changes on upgrade (#475). Installing a build over a plugin an
// agent already has is an upgrade, whatever route it takes: what the
// new build may do is compared with what the installed one may do,
// over the families granted after the change, and a change that
// widens it needs the operator's approval unless the build is the
// system publisher's.

// CodeScopeChangeNeedsApproval: the build widens what the installed
// plugin may do and the request did not approve that change.
const CodeScopeChangeNeedsApproval = string(apierror.CodeScopeChangeNeedsApproval)

// ScopeChange is how replacing an installed plugin with a build
// changes what it may do on the host.
type ScopeChange struct {
	PluginID    string `json:"plugin_id"`
	FromVersion string `json:"from_version"`
	ToVersion   string `json:"to_version"`
	// Known is false when the agent did not report the installed
	// plugin's declared scopes (built before #475): the change cannot
	// be computed and needs approval; Scopes shows the whole new scope.
	Known bool `json:"known"`
	// PublisherChanged: the build is signed by another key than the
	// installed plugin (FromKeyID, ToKeyID).
	PublisherChanged bool   `json:"publisher_changed,omitempty"`
	FromKeyID        string `json:"from_key_id,omitempty"`
	ToKeyID          string `json:"to_key_id"`
	// AddedFamilies are capability families granted after the change
	// that were not granted before.
	AddedFamilies []string `json:"added_families,omitempty"`
	// Widened maps a family granted before and after to the entries
	// (paths, commands, hosts) only the new manifest declares.
	Widened map[string][]string `json:"widened,omitempty"`
	// Narrowed maps a granted family to the entries only the installed
	// manifest declares.
	Narrowed map[string][]string `json:"narrowed,omitempty"`
	// Revoked are families granted before that the new manifest no
	// longer requests: they are dropped.
	Revoked []string `json:"revoked,omitempty"`
	// NewlyDeclared are families the new manifest requests and the
	// installed one did not. They stay ungranted unless the request
	// grants them (then they are in AddedFamilies too).
	NewlyDeclared []string `json:"newly_declared,omitempty"`
	// Granted is the grant the build is installed with.
	Granted []string `json:"granted_capabilities"`
	// Scopes is the new manifest's scope of the granted families.
	Scopes []plugin.CapabilityScope `json:"scopes"`
	// Widens: the change needs approval (unknown, another publisher,
	// a family added or an entry widened).
	Widens bool `json:"widens"`
	// Digest names this exact change: a request approves it by
	// sending it back as scope_digest.
	Digest string `json:"digest"`
}

// ScopeApproval is a request's approval of a scope change.
type ScopeApproval struct {
	// Confirm approves the change.
	Confirm bool `json:"confirm_scope_change,omitempty"`
	// Digest, when set, limits the approval to the change with this
	// ScopeChange.Digest. Required with Confirm in bulk calls.
	Digest string `json:"scope_digest,omitempty"`
}

// approves reports whether a lets ch through.
func (a ScopeApproval) approves(ch *ScopeChange) bool {
	if ch == nil || !ch.Widens {
		return true
	}
	return a.Confirm && (a.Digest == "" || a.Digest == ch.Digest)
}

// PluginScopeChangeNeedsApproval is the cause of an
// install or upgrade error: the build widens what the installed plugin
// may do and the request did not approve this change.
type PluginScopeChangeNeedsApproval struct {
	Change *ScopeChange
}

func (e *PluginScopeChangeNeedsApproval) Error() string {
	return e.Change.PluginID + "@" + e.Change.ToVersion + ": the scope change from " + e.Change.FromVersion +
		" needs approval (confirm_scope_change)"
}

func needsApproval(ch *ScopeChange) error {
	e := &PluginScopeChangeNeedsApproval{Change: ch}
	return &Error{Kind: apierror.CodeScopeChangeNeedsApproval, Msg: e.Error(), Err: e}
}

// alwaysGranted is the family every plugin has, granted or not.
const alwaysGranted = string(plugin.CapLog)

// upgradeGrants is the grant of an upgrade: the installed grants the
// new manifest still requests, plus requested, which must all be
// requested by the manifest.
func upgradeGrants(current, requested []string, m *plugin.Manifest) ([]string, error) {
	declared := capStrings(m.DeclaredCapabilities())
	var bad []string
	for _, r := range requested {
		if !slices.Contains(declared, r) {
			bad = append(bad, r)
		}
	}
	if len(bad) > 0 {
		return nil, Errorf(apierror.CodeInvalidArgument, "granted_capabilities: %s not requested by %s@%s", strings.Join(bad, ", "), m.ID, m.Version)
	}
	out := []string{}
	for _, f := range declared {
		if slices.Contains(current, f) || slices.Contains(requested, f) {
			out = append(out, f)
		}
	}
	return out, nil
}

func capStrings(ids []plugin.CapabilityID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	return out
}

// computeScopeChange compares the installed plugin with build m,
// signed by keyID, installed with granted.
func computeScopeChange(installed *v2pb.PluginInfo, m *plugin.Manifest, keyID string, granted []string) *ScopeChange {
	current := installed.GetCapabilities()
	newScopes := m.CapabilityScopes()
	ch := &ScopeChange{
		PluginID: m.ID, FromVersion: installed.GetVersion(), ToVersion: m.Version,
		Known:     len(installed.GetDeclaredScopes()) > 0,
		FromKeyID: strings.ToLower(installed.GetPublisherKeyId()), ToKeyID: strings.ToLower(keyID),
		Granted: sortedSet(granted), Scopes: scopesOf(newScopes, granted),
	}
	ch.PublisherChanged = ch.FromKeyID != "" && ch.FromKeyID != ch.ToKeyID
	for _, f := range ch.Granted {
		if f != alwaysGranted && !slices.Contains(current, f) {
			ch.AddedFamilies = append(ch.AddedFamilies, f)
		}
	}
	declared := capStrings(m.DeclaredCapabilities())
	for _, f := range sortedSet(current) {
		if f != alwaysGranted && !slices.Contains(declared, f) {
			ch.Revoked = append(ch.Revoked, f)
		}
	}
	if ch.Known {
		oldScopes := plugin.ScopesFromProto(installed.GetDeclaredScopes())
		d := plugin.DiffScopes(oldScopes, newScopes, plugin.CapabilityIDsFromStrings(ch.Granted))
		ch.NewlyDeclared = d.AddedFamilies
		ch.Widened = pickFamilies(d.Widened, func(f string) bool { return slices.Contains(ch.Granted, f) && slices.Contains(current, f) })
		ch.Narrowed = pickFamilies(d.Narrowed, func(f string) bool { return slices.Contains(ch.Granted, f) })
	}
	ch.Widens = !ch.Known || ch.PublisherChanged || len(ch.AddedFamilies) > 0 || len(ch.Widened) > 0
	ch.Digest = ch.digest()
	return ch
}

// digest hashes what the approval of ch covers.
func (ch *ScopeChange) digest() string {
	b, _ := json.Marshal(struct {
		P, F, T, K string
		Known      bool
		Added      []string
		Widened    map[string][]string
		Granted    []string
	}{ch.PluginID, ch.FromVersion, ch.ToVersion, ch.FromKeyID + ">" + ch.ToKeyID, ch.Known, ch.AddedFamilies, ch.Widened, ch.Granted})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

func pickFamilies(m map[string][]string, keep func(string) bool) map[string][]string {
	var out map[string][]string
	for f, v := range m {
		if keep(f) {
			if out == nil {
				out = map[string][]string{}
			}
			out[f] = v
		}
	}
	return out
}

// scopesOf is the scopes of the families in granted (log always).
func scopesOf(scopes []plugin.CapabilityScope, granted []string) []plugin.CapabilityScope {
	out := []plugin.CapabilityScope{}
	for _, s := range scopes {
		if s.Family == alwaysGranted || slices.Contains(granted, s.Family) {
			out = append(out, s)
		}
	}
	return out
}

func sortedSet(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	out = slices.Compact(out)
	if out == nil {
		out = []string{}
	}
	return out
}

// findPlugin is the plugin id of list, nil when it is not there.
func findPlugin(list []*v2pb.PluginInfo, id string) *v2pb.PluginInfo {
	for _, p := range list {
		if p.GetId() == id {
			return p
		}
	}
	return nil
}

// CompareVersions orders plugin versions by semantic versioning
// (1.10.0 after 1.9.0); a "v" prefix is optional. A version that is
// not semver sorts before every valid one, and two such versions
// compare as strings.
func CompareVersions(a, b string) int {
	va, vb := semverOf(a), semverOf(b)
	switch {
	case va != "" && vb != "":
		return semver.Compare(va, vb)
	case va != "":
		return 1
	case vb != "":
		return -1
	}
	return strings.Compare(a, b)
}

func semverOf(v string) string {
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return ""
	}
	return v
}
