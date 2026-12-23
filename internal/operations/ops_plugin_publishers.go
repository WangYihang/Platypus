package operations

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Plugin publisher trust (#475). Every plugin is signed with a
// minisign key; the agent checks the signature against the key the
// server sends with it, so the server decides which keys may sign
// what it installs. A key is trusted when it is the system publisher
// key compiled into the server, when an admin trusted it
// (plugin_publishers), or when the marketplace index lists it for the
// version being installed and no admin decided against it. Installs signed by any other key are refused
// unless plugins.allow_unknown_publishers is on.

// Publisher statuses, strongest first.
const (
	PublisherSystem      = "system"
	PublisherTrusted     = "trusted"
	PublisherMarketplace = "marketplace"
	PublisherUnknown     = "unknown"
)

// Publisher refusal codes.
const (
	// CodePublisherNotTrusted: the build is signed by a key that is not
	// trusted and unknown publishers are not allowed.
	CodePublisherNotTrusted = string(apierror.CodePublisherNotTrusted)
	// CodePublisherKeyConflict: the key claims a key id the server
	// already knows with another key.
	CodePublisherKeyConflict = string(apierror.CodePublisherKeyConflict)
)

// PluginPublisherRefused is the cause of an install error:
// the server will not install a build signed by its key. Code is one
// of the CodePublisher* codes.
type PluginPublisherRefused struct {
	PluginID string
	Version  string
	Code     string
	KeyID    string
	Reason   string
}

func (e *PluginPublisherRefused) Error() string {
	return e.PluginID + "@" + e.Version + ": " + e.Reason
}

func publisherRefused(b *PluginBuild, code, keyID, reason string) error {
	e := &PluginPublisherRefused{PluginID: b.PluginID, Version: b.Version, Code: code, KeyID: keyID, Reason: reason}
	return &Error{Kind: apierror.Code(code), Msg: e.Error(), Err: e}
}

// parsePublisherKey reads a minisign public key: a whole .pub file or
// its key line alone.
func parsePublisherKey(raw []byte) (minisign.PublicKey, string, error) {
	text := strings.TrimSpace(string(raw))
	if !strings.Contains(text, "\n") {
		text = "untrusted comment: \n" + text
	}
	return pluginbundle.LoadPublicKeyFromBytes([]byte(text))
}

// checkPublisher vets the key that signs build before anything reaches
// an agent, and returns its status: the manifest must name the key,
// the key must not conflict with the one stored for its id, and it
// must be trusted unless unknown publishers are allowed. The first
// sight of a key is recorded, untrusted. The audit row gets the key id
// and status.
func (s *Service) checkPublisher(ctx context.Context, c *Call, b *PluginBuild) (vettedPublisher, error) {
	keyID, status, err := s.classifyPublisher(ctx, c, b)
	if err != nil {
		return vettedPublisher{}, err
	}
	if err := s.trustDecision(b, keyID, status); err != nil {
		return vettedPublisher{}, err
	}
	return vettedPublisher{KeyID: keyID, Status: status}, nil
}

// vettedPublisher is the key that signs a build and its status.
type vettedPublisher struct {
	KeyID  string
	Status string
}

// trustDecision refuses a key of status unknown unless unknown
// publishers are allowed.
func (s *Service) trustDecision(b *PluginBuild, keyID, status string) error {
	if status != PublisherUnknown || settings.New(s.db, nil).PluginsAllowUnknownPublishers() {
		return nil
	}
	log.Info("plugin install: refused %s@%s: publisher key %s is not trusted", b.PluginID, b.Version, keyID)
	return publisherRefused(b, CodePublisherNotTrusted, keyID,
		"publisher key "+keyID+" is not trusted; a server admin can trust it under Plugin publishers")
}

// classifyPublisher reads the key that signs b, verifies b with it and
// returns its id and status (checkPublisher without the trust decision).
func (s *Service) classifyPublisher(ctx context.Context, c *Call, b *PluginBuild) (keyID, status string, err error) {
	pk, keyID, err := parsePublisherKey(b.PublisherPubkey)
	if err != nil {
		return "", "", Errorf(apierror.CodeInvalidArgument, "publisher_pubkey: %v", err)
	}
	m, err := pluginbundle.ParseManifest(b.Manifest)
	if err != nil {
		return "", "", Errorf(apierror.CodeInvalidArgument, "manifest: %v", err)
	}
	if !pluginbundle.KeyIDMatches(m.Signature.KeyID, pk) {
		return "", "", Errorf(apierror.CodeInvalidArgument, "manifest signature.key_id %q does not name the publisher key %s", m.Signature.KeyID, keyID)
	}
	c.setMeta("publisher_key_id", keyID)
	if !pluginbundle.MaySignID(b.PluginID, pk, s.bulk.SystemKey) {
		return "", "", Errorf(apierror.CodeInvalidArgument,
			"%s@%s: ids under %s are reserved for the plugins that come with Platypus, and key %s is not theirs; the plugin needs an id of its own",
			b.PluginID, b.Version, pluginbundle.ReservedIDPrefix, keyID)
	}
	status, err = s.publisherStatus(ctx, c, b, pk, keyID)
	if err != nil {
		return "", "", err
	}
	c.setMeta("publisher_status", status)
	return keyID, status, verifyBuild(b, pk)
}

// verifyPackage is a variable for the tests of system builds, which
// cannot be signed here.
var verifyPackage = pluginbundle.VerifyPackage

// verifyBuild refuses a build whose signature does not cover its files,
// or that is not the version it is offered as. The agent checks again;
// one built before #568 does not check the manifest.
func verifyBuild(b *PluginBuild, pk minisign.PublicKey) error {
	if b.verified {
		return nil
	}
	m, err := verifyPackage(pk, b.Manifest, b.Wasm, b.Signature)
	switch {
	case errors.Is(err, pluginbundle.ErrManifestNotSigned):
		return Errorf(apierror.CodeManifestNotSigned, "%s@%s: the signature does not cover plugin.yaml; the publisher has to sign it again", b.PluginID, b.Version)
	case err != nil:
		return Errorf(apierror.CodeInvalidArgument, "%s@%s: %v", b.PluginID, b.Version, err)
	}
	if m.ID != b.PluginID || m.Version != b.Version {
		return Errorf(apierror.CodeInvalidArgument, "plugin.yaml is %s@%s, not %s@%s", m.ID, m.Version, b.PluginID, b.Version)
	}
	b.verified = true
	return nil
}

// publisherStatus classifies pk, refusing a key that conflicts with the
// one known for its id, and records a key seen for the first time.
func (s *Service) publisherStatus(ctx context.Context, c *Call, b *PluginBuild, pk minisign.PublicKey, keyID string) (string, error) {
	if keyID == pluginbundle.SystemPublisherKeyID() {
		if pluginbundle.IsSystemPublisherKey(pk) {
			return PublisherSystem, nil
		}
		return "", publisherRefused(b, CodePublisherKeyConflict, keyID,
			"key id "+keyID+" is the system publisher's, but the key differs")
	}
	line := pluginbundle.PublicKeyLine(pk)
	repo := s.db.PluginPublishers()
	row, err := repo.Get(ctx, keyID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
	case err != nil:
		return "", &Error{Kind: apierror.CodeInternal, Msg: "load publisher key", Err: err}
	case row.Pubkey != "" && row.Pubkey != line:
		return "", publisherRefused(b, CodePublisherKeyConflict, keyID,
			"key id "+keyID+" is already known with a different key")
	}
	if err != nil || row.Pubkey == "" {
		if _, err := repo.RecordSeen(ctx, keyID, line, pluginActor(c), time.Now().Unix()); err != nil {
			return "", &Error{Kind: apierror.CodeInternal, Msg: "record publisher key", Err: err}
		}
	}
	return keyStatus(row, listedKey(b.ListedPubkey, line)), nil
}

// keyStatus is the status of the key of row, the zero row for one that is
// not stored; listed says the marketplace index lists it for the plugin.
// An admin's decision, either way, goes before the listing.
func keyStatus(row storage.PluginPublisher, listed bool) string {
	switch {
	case row.Trusted:
		return PublisherTrusted
	case listed && row.DecidedAt == 0:
		return PublisherMarketplace
	}
	return PublisherUnknown
}

// PublisherKeyStatus classifies the publisher key pubkey as an install
// of pluginID would, without recording or refusing it: system,
// trusted, marketplace or unknown. A key whose id the server knows
// with another key is unknown (its install would be refused).
func (s *Service) PublisherKeyStatus(ctx context.Context, pubkey []byte, pluginID string) string {
	pk, keyID, err := parsePublisherKey(pubkey)
	switch {
	case err != nil:
		return PublisherUnknown
	case keyID == pluginbundle.SystemPublisherKeyID():
		if pluginbundle.IsSystemPublisherKey(pk) {
			return PublisherSystem
		}
		return PublisherUnknown
	}
	row, err := s.db.PluginPublishers().Get(ctx, keyID)
	switch {
	case err == nil && row.Pubkey != "" && row.Pubkey != pluginbundle.PublicKeyLine(pk):
		return PublisherUnknown
	case err != nil && !errors.Is(err, storage.ErrNotFound):
		log.Warn("plugin publishers: load key %s: %v", keyID, err)
		return PublisherUnknown
	}
	return keyStatus(row, len(s.listedVersions(ctx, pluginID, keyID)) > 0)
}

// listedKey reports whether the marketplace key file listed is line.
func listedKey(listed []byte, line string) bool {
	if len(listed) == 0 {
		return false
	}
	pk, _, err := parsePublisherKey(listed)
	return err == nil && pluginbundle.PublicKeyLine(pk) == line
}

// RecordSeenPublishers records the publisher keys of plugins agentID
// reports installed, by id, untrusted, when the server has not seen
// them yet (#475): keys installed before the server kept a trust list
// show up there for an admin to decide on. The system key is skipped.
// Failures are logged only.
func (b *PluginBlocks) RecordSeenPublishers(ctx context.Context, agentID string, keyIDs []string) {
	if b == nil {
		return
	}
	recordSeenPublishers(ctx, b.db, "agent:"+agentID, keyIDs)
}

func recordSeenPublishers(ctx context.Context, db *storage.DB, by string, keyIDs []string) {
	sys := pluginbundle.SystemPublisherKeyID()
	done := map[string]bool{sys: true, "": true}
	now := time.Now().Unix()
	for _, id := range keyIDs {
		if done[id] {
			continue
		}
		done[id] = true
		if _, err := db.PluginPublishers().RecordSeen(ctx, id, "", by, now); err != nil {
			log.Warn("plugin publishers: record key %s seen by %s: %v", id, by, err)
		}
	}
}

// PluginPublishersRequest asks for one page of the publisher keys.
type PluginPublishersRequest struct {
	ListPage
}

func (*PluginPublishersRequest) scope() Scope { return Scope{Server: true} }

// PluginPublisherView is one publisher key with its status.
type PluginPublisherView struct {
	KeyID string `json:"key_id"`
	Name  string `json:"name"`
	// Pubkey is the key line of the .pub file; empty when the key is
	// known only by id (an agent reported it).
	Pubkey string `json:"pubkey"`
	// Status is one of the Publisher* statuses.
	Status      string `json:"status" enums:"system,trusted,marketplace,unknown"`
	FirstSeenAt int64  `json:"first_seen_at_unix,omitempty"`
	FirstSeenBy string `json:"first_seen_by,omitempty"`
	DecidedAt   int64  `json:"decided_at_unix,omitempty"`
	DecidedBy   string `json:"decided_by,omitempty"`
	// MarketplacePlugins are the plugins the marketplace index lists
	// with this key.
	MarketplacePlugins []string `json:"marketplace_plugins,omitempty"`
}

// PluginPublishers is one page of the publisher keys: the system key
// first, then by key id.
type PluginPublishers struct {
	Publishers []PluginPublisherView `json:"publishers"`
	NextCursor string                `json:"next_cursor,omitempty"`
}

// TrustPluginPublisherRequest trusts a key; Pubkey is its .pub file or
// key line, which must have KeyID.
type TrustPluginPublisherRequest struct {
	KeyID  string `json:"key_id"`
	Pubkey string `json:"pubkey"`
	Name   string `json:"name,omitempty"`
}

func (*TrustPluginPublisherRequest) scope() Scope { return Scope{Server: true} }

// UntrustPluginPublisherRequest withdraws trust from a key.
type UntrustPluginPublisherRequest struct {
	KeyID string `json:"key_id"`
}

func (*UntrustPluginPublisherRequest) scope() Scope { return Scope{Server: true} }

func publisherAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryServer, Action: action}
}

func (s *Service) registerPluginPublishers() {
	s.ListPluginPublishers = define(s, Spec{Name: "list_plugin_publishers", Action: authz.AdminSettings}, s.listPluginPublishers)
	s.TrustPluginPublisher = define(s, Spec{
		Name: "trust_plugin_publisher", Action: authz.AdminSettings, SideEffect: Destructive,
		Audit: publisherAudit("plugin.publisher.trust"),
	}, s.trustPluginPublisher)
	s.UntrustPluginPublisher = define(s, Spec{
		Name: "untrust_plugin_publisher", Action: authz.AdminSettings, SideEffect: Destructive,
		Audit: publisherAudit("plugin.publisher.untrust"),
	}, s.untrustPluginPublisher)
}

func (s *Service) listPluginPublishers(ctx context.Context, _ *Call, req *PluginPublishersRequest) (*PluginPublishers, error) {
	opts, err := req.page()
	if err != nil {
		return nil, err
	}
	rows, err := s.db.PluginPublishers().List(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list publisher keys", Err: err}
	}
	listings, err := s.db.PluginPublishers().MarketplaceListings(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list marketplace keys", Err: err}
	}
	sysPK, sysID, _ := pluginbundle.LoadPublicKeyFromBytes([]byte(pluginbundle.SystemPublisherKey))
	out := []PluginPublisherView{{KeyID: sysID, Name: "Platypus system", Pubkey: pluginbundle.PublicKeyLine(sysPK), Status: PublisherSystem}}
	byID := map[string]int{}
	for _, r := range rows {
		byID[r.KeyID] = len(out)
		v := PluginPublisherView{
			KeyID: r.KeyID, Name: r.Name, Pubkey: r.Pubkey, Status: keyStatus(r, false),
			FirstSeenAt: r.FirstSeenAt, FirstSeenBy: r.FirstSeenBy, DecidedAt: r.DecidedAt, DecidedBy: r.DecidedBy,
		}
		out = append(out, v)
	}
	out = mergeMarketplaceKeys(out, byID, listings, sysID)
	slices.SortFunc(out[1:], func(a, b PluginPublisherView) int { return strings.Compare(a.KeyID, b.KeyID) })
	page, next, err := pagePublishers(out, opts)
	if err != nil {
		return nil, err
	}
	return &PluginPublishers{Publishers: page, NextCursor: next}, nil
}

// pagePublishers cuts one page from keys, the system key first and the
// others by key id (#518: every growing list pages). The list is built
// in memory from the trust list and the marketplace index, so it pages
// there; the cursor is the last key id of the previous page, and the
// system key's id resumes at the first other key.
func pagePublishers(keys []PluginPublisherView, opts storage.PageOpts) ([]PluginPublisherView, string, error) {
	rest := keys
	if opts.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(opts.Cursor)
		if err != nil || len(raw) == 0 {
			return nil, "", Errorf(apierror.CodeInvalidArgument, "invalid cursor")
		}
		after := string(raw)
		rest = keys[1:]
		if after != keys[0].KeyID {
			i, _ := slices.BinarySearchFunc(rest, after, func(v PluginPublisherView, k string) int { return strings.Compare(v.KeyID, k) })
			for i < len(rest) && rest[i].KeyID <= after {
				i++
			}
			rest = rest[i:]
		}
	}
	size := opts.Size()
	if len(rest) <= size {
		return rest, "", nil
	}
	rest = rest[:size]
	return rest, base64.RawURLEncoding.EncodeToString([]byte(rest[size-1].KeyID)), nil
}

// mergeMarketplaceKeys adds the keys the marketplace index lists to
// out (byID indexes it): a key already there gains the plugins listed
// with it and, when no admin decided on it, the marketplace status.
func mergeMarketplaceKeys(out []PluginPublisherView, byID map[string]int, listings []storage.MarketplaceListing, sysID string) []PluginPublisherView {
	for _, l := range listings {
		pk, keyID, err := parsePublisherKey(l.PubkeyFile)
		if err != nil || keyID == sysID {
			continue
		}
		i, ok := byID[keyID]
		if !ok {
			i = len(out)
			byID[keyID] = i
			out = append(out, PluginPublisherView{KeyID: keyID, Pubkey: pluginbundle.PublicKeyLine(pk), Status: PublisherMarketplace})
		}
		v := &out[i]
		if v.Status == PublisherUnknown && v.DecidedAt == 0 {
			v.Status = PublisherMarketplace
		}
		if !slices.Contains(v.MarketplacePlugins, l.PluginID) {
			v.MarketplacePlugins = append(v.MarketplacePlugins, l.PluginID)
		}
	}
	return out
}

func (s *Service) trustPluginPublisher(ctx context.Context, c *Call, req *TrustPluginPublisherRequest) (*PluginPublisherView, error) {
	keyID := strings.ToLower(strings.TrimSpace(req.KeyID))
	c.setTarget("plugin_publisher", keyID, keyID)
	pk, gotID, err := parsePublisherKey([]byte(req.Pubkey))
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "pubkey: %v", err)
	}
	if gotID != keyID {
		return nil, Errorf(apierror.CodeInvalidArgument, "pubkey has key id %s, not %s", gotID, keyID)
	}
	if pluginbundle.IsSystemPublisherKey(pk) || keyID == pluginbundle.SystemPublisherKeyID() {
		return nil, Errorf(apierror.CodeInvalidArgument, "the system publisher key is always trusted")
	}
	name := strings.TrimSpace(req.Name)
	if len(name) > 200 {
		return nil, Errorf(apierror.CodeInvalidArgument, "name: at most 200 bytes")
	}
	c.setMeta("name", name)
	line := pluginbundle.PublicKeyLine(pk)
	repo := s.db.PluginPublishers()
	row, err := repo.Get(ctx, keyID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load publisher key", Err: err}
	case row.Pubkey != "" && row.Pubkey != line:
		return nil, Errorf(apierror.CodeConflict, "key id %s is already known with a different key", keyID)
	}
	if err := repo.SetTrust(ctx, keyID, line, name, true, pluginActor(c), time.Now().Unix()); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "trust publisher key", Err: err}
	}
	row, err = repo.Get(ctx, keyID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load publisher key", Err: err}
	}
	return &PluginPublisherView{
		KeyID: row.KeyID, Name: row.Name, Pubkey: row.Pubkey, Status: PublisherTrusted,
		FirstSeenAt: row.FirstSeenAt, FirstSeenBy: row.FirstSeenBy, DecidedAt: row.DecidedAt, DecidedBy: row.DecidedBy,
	}, nil
}

func (s *Service) untrustPluginPublisher(ctx context.Context, c *Call, req *UntrustPluginPublisherRequest) (*Done, error) {
	keyID := strings.ToLower(strings.TrimSpace(req.KeyID))
	c.setTarget("plugin_publisher", keyID, keyID)
	err := s.db.PluginPublishers().Untrust(ctx, keyID, pluginActor(c), time.Now().Unix())
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return nil, Errorf(apierror.CodeNotFound, "no publisher key %s", keyID)
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "untrust publisher key", Err: err}
	}
	return &Done{}, nil
}
