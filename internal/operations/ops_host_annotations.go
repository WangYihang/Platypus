package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Host notes and tags. Reading uses hosts:read; editing needs
// hosts:annotate. Notes and tags are user content stored verbatim and
// never interpreted as markup here — clients render them safely.

// Annotation limits. A note is a paragraph or two, not a document; a
// tag key is a short label and its value a short string.
const (
	maxNoteLen     = 16384
	maxTagKeyLen   = 64
	maxTagValueLen = 256
)

// HostNoteView is a host's note as the API returns it.
type HostNoteView struct {
	Note          string `json:"note"`
	UpdatedBy     string `json:"updated_by,omitempty"`
	UpdatedAtUnix int64  `json:"updated_at_unix,omitempty"`
}

// HostTagView is one tag as the API returns it.
type HostTagView struct {
	Key           string `json:"key"`
	Value         string `json:"value,omitempty"`
	CreatedBy     string `json:"created_by,omitempty"`
	CreatedAtUnix int64  `json:"created_at_unix,omitempty"`
}

// HostAnnotationsResult is a host's note and tags together. CanEdit
// says whether the caller holds hosts:annotate on this host, so a
// client can show or hide its edit controls; the edit operations
// still enforce it.
type HostAnnotationsResult struct {
	Note HostNoteView  `json:"note"`
	Tags []HostTagView `json:"tags"`
	// Whether the caller holds hosts:annotate on this host.
	CanEdit bool `json:"can_edit"`
}

// HostAnnotationsRequest names the host whose annotations to read.
type HostAnnotationsRequest struct {
	HostTarget
}

func (r *HostAnnotationsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SetHostNoteRequest replaces a host's note.
type SetHostNoteRequest struct {
	HostTarget
	Note string `json:"note"`
}

func (r *SetHostNoteRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SetHostTagRequest adds or updates one tag on a host.
type SetHostTagRequest struct {
	HostTarget
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
}

func (r *SetHostTagRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// DeleteHostTagRequest removes one tag from a host.
type DeleteHostTagRequest struct {
	HostTarget
	Key string `json:"key"`
}

func (r *DeleteHostTagRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// DeleteHostTagResult reports whether a tag was removed.
type DeleteHostTagResult struct {
	Removed bool `json:"removed"`
}

// MaxBulkTagHosts caps the hosts of one bulk tag change.
const MaxBulkTagHosts = 500

// BulkTagHostsRequest adds one tag to every listed host of a project,
// or removes it by key.
type BulkTagHostsRequest struct {
	Project string   `json:"project"`
	HostIDs []string `json:"host_ids"`
	Key     string   `json:"key"`
	Value   string   `json:"value,omitempty"`
	Remove  bool     `json:"remove,omitempty"`
}

func (r *BulkTagHostsRequest) scope() Scope { return Scope{Project: r.Project} }

// BulkTagHostsResult counts the hosts named and those that changed; the
// others had the tag already, or had none to remove.
type BulkTagHostsResult struct {
	Hosts   int `json:"hosts"`
	Changed int `json:"changed"`
}

// HostsByTagRequest filters a project's hosts by a tag.
type HostsByTagRequest struct {
	Project string `json:"project"`
	Key     string `json:"key"`
	// Value "" matches any value for the key; a value matches exactly.
	Value string `json:"value,omitempty"`
}

func (r *HostsByTagRequest) scope() Scope { return Scope{Project: r.Project} }

// HostsByTagResult lists the matching host ids.
type HostsByTagResult struct {
	HostIDs []string `json:"host_ids"`
}

func (s *Service) registerHostAnnotations() {
	s.GetHostAnnotations = define(s, Spec{
		Name:   "get_host_annotations",
		Action: authz.HostsRead,
		Reach:  ReachHost,
		Audit:  &AuditSpec{Category: storage.CategoryAgent, Action: "host.annotations.view", Reads: true, Target: TargetHost},
	}, s.getHostAnnotations)
	s.SetHostNote = define(s, Spec{
		Name:       "set_host_note",
		Action:     authz.HostsAnnotate,
		Reach:      ReachHost,
		SideEffect: Destructive,
		Audit:      &AuditSpec{Category: storage.CategoryAgent, Action: "host.note.set"},
	}, s.setHostNote)
	s.SetHostTag = define(s, Spec{
		Name:       "set_host_tag",
		Action:     authz.HostsAnnotate,
		Reach:      ReachHost,
		SideEffect: Additive,
		Audit:      &AuditSpec{Category: storage.CategoryAgent, Action: "host.tag.set"},
	}, s.setHostTag)
	s.DeleteHostTag = define(s, Spec{
		Name:       "delete_host_tag",
		Action:     authz.HostsAnnotate,
		Reach:      ReachHost,
		SideEffect: Destructive,
		Audit:      &AuditSpec{Category: storage.CategoryAgent, Action: "host.tag.delete"},
	}, s.deleteHostTag)
	s.BulkTagHosts = define(s, Spec{
		Name:       "bulk_tag_hosts",
		Action:     authz.HostsAnnotate,
		Reach:      ReachFiltered,
		SideEffect: Destructive,
		Audit:      &AuditSpec{Category: storage.CategoryAgent, Action: "host.tag.bulk", Target: TargetProject},
	}, s.bulkTagHosts)
	s.ListHostsByTag = define(s, Spec{
		Name:   "list_hosts_by_tag",
		Action: authz.HostsRead,
		Reach:  ReachFiltered,
	}, s.listHostsByTag)
}

func (s *Service) getHostAnnotations(ctx context.Context, c *Call, _ *HostAnnotationsRequest) (*HostAnnotationsResult, error) {
	note, err := s.db.HostAnnotations().Note(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load host note", Err: err}
	}
	tags, err := s.db.HostAnnotations().Tags(ctx, c.Host.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load host tags", Err: err}
	}
	canEdit, err := s.authz.Can(ctx, &c.Caller.Principal, authz.HostsAnnotate, c.Resource)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	return &HostAnnotationsResult{Note: noteView(note), Tags: tagViews(tags), CanEdit: canEdit}, nil
}

func (s *Service) setHostNote(ctx context.Context, c *Call, req *SetHostNoteRequest) (*HostNoteView, error) {
	if len(req.Note) > maxNoteLen {
		return nil, Errorf(apierror.CodeInvalidArgument, "note too long (max %d bytes)", maxNoteLen)
	}
	c.setMeta("length", len(req.Note))
	now := time.Now().UTC().Unix()
	if err := s.db.HostAnnotations().SetNote(ctx, c.Host.ID, c.Host.ProjectID, req.Note, c.Caller.Username, now); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "save host note", Err: err}
	}
	v := HostNoteView{Note: req.Note, UpdatedBy: c.Caller.Username, UpdatedAtUnix: now}
	return &v, nil
}

func (s *Service) setHostTag(ctx context.Context, c *Call, req *SetHostTagRequest) (*HostTagView, error) {
	key, err := tagToSet(req.Key, req.Value)
	if err != nil {
		return nil, err
	}
	c.setMeta("key", key)
	if err := s.writesTag(ctx, c, key); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Unix()
	if err := s.db.HostAnnotations().SetTag(ctx, c.Host.ID, c.Host.ProjectID, key, req.Value, c.Caller.Username, now); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "save host tag", Err: err}
	}
	v := HostTagView{Key: key, Value: req.Value, CreatedBy: c.Caller.Username, CreatedAtUnix: now}
	return &v, nil
}

func (s *Service) deleteHostTag(ctx context.Context, c *Call, req *DeleteHostTagRequest) (*DeleteHostTagResult, error) {
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "tag key required")
	}
	c.setMeta("key", key)
	if err := s.writesTag(ctx, c, key); err != nil {
		return nil, err
	}
	removed, err := s.db.HostAnnotations().DeleteTag(ctx, c.Host.ID, key)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete host tag", Err: err}
	}
	return &DeleteHostTagResult{Removed: removed}, nil
}

// writesTag refuses c, which sets or removes the tag key, to somebody without
// projects:settings if the hosts that a member sees depend on that key: the tag
// gives access. The write asks again (stillAllowed).
func (s *Service) writesTag(ctx context.Context, c *Call, key string) error {
	c.tagKey = key
	keys, err := s.db.Projects().ProtectedTagKeys(ctx, c.Resource.ProjectID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "load protected tags", Err: err}
	}
	if !slices.Contains(keys, key) {
		return nil
	}
	ok, err := s.authz.Uses(ctx, &c.Caller.Principal, authz.ProjectsSettings, authz.Resource{ProjectID: c.Resource.ProjectID})
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	if !ok {
		return Errorf(apierror.CodeForbidden, "the tag %s decides which hosts a member sees: changing it needs %s", key, authz.ProjectsSettings)
	}
	return nil
}

// tagToSet is the trimmed key of a tag to write, if the tag is valid.
func tagToSet(key, value string) (string, error) {
	key = strings.TrimSpace(key)
	if err := validateTagKey(key); err != nil {
		return "", Errorf(apierror.CodeInvalidArgument, "tag key: %v", err)
	}
	if err := validateTagValue(value); err != nil {
		return "", Errorf(apierror.CodeInvalidArgument, "tag value: %v", err)
	}
	return key, nil
}

// bulkTagHosts changes one tag on every listed host, or, when one of
// them is archived or not in the project, on none. It touches only the
// server's database, so it is no bulk task.
func (s *Service) bulkTagHosts(ctx context.Context, c *Call, req *BulkTagHostsRequest) (*BulkTagHostsResult, error) {
	reach := c.visible()
	key, err := tagToSet(req.Key, req.Value)
	if err != nil {
		return nil, err
	}
	if req.Remove && req.Value != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "a tag is removed by its key; leave value out")
	}
	ids := slices.Compact(slices.Sorted(slices.Values(req.HostIDs)))
	switch {
	case len(ids) == 0:
		return nil, Errorf(apierror.CodeInvalidArgument, "host_ids must be non-empty")
	case len(ids) > MaxBulkTagHosts:
		return nil, Errorf(apierror.CodeInvalidArgument, "%d hosts named; at most %d per bulk call", len(ids), MaxBulkTagHosts)
	}
	c.setMeta("key", key)
	c.setMeta("remove", req.Remove)
	c.setMeta("hosts", len(ids))
	c.setMeta("host_ids", ids)
	if err := s.writesTag(ctx, c, key); err != nil {
		return nil, err
	}
	seen, err := s.db.Hosts().Reached(ctx, reach, ids...)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
	}
	gone := Errorf(apierror.CodeNotFound, "some of the hosts are archived or not in the project; nothing changed")
	if len(seen) < len(ids) {
		return nil, gone
	}
	var changed int64
	if tags := s.db.HostAnnotations(); req.Remove {
		changed, err = tags.DeleteTagOnHosts(ctx, req.Project, ids, key)
	} else {
		changed, err = tags.SetTagOnHosts(ctx, req.Project, ids, key, req.Value, c.Caller.Username, time.Now().UTC().Unix())
	}
	if errors.Is(err, storage.ErrNotFound) {
		return nil, gone
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "tag hosts", Err: err}
	}
	c.setMeta("changed", changed)
	return &BulkTagHostsResult{Hosts: len(ids), Changed: int(changed)}, nil
}

func (s *Service) listHostsByTag(ctx context.Context, c *Call, req *HostsByTagRequest) (*HostsByTagResult, error) {
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "tag key required")
	}
	ids, err := s.db.HostAnnotations().HostIDsByTag(ctx, c.visible(), req.Project, key, req.Value)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts by tag", Err: err}
	}
	return &HostsByTagResult{HostIDs: ids}, nil
}

// ParseTagFilters parses the tag filters of list_hosts: "key" for any value,
// "key=value" for that one. The key is checked as on write, the value compared
// as it is; "key=" is "key". Blank ones are skipped. A host must match all.
func ParseTagFilters(raw []string) ([]storage.TagFilter, error) {
	var out []storage.TagFilter
	for _, r := range raw {
		if strings.TrimSpace(r) == "" {
			continue
		}
		key, value, _ := strings.Cut(r, "=")
		key = strings.TrimSpace(key)
		if err := validateTagKey(key); err != nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "tag filter %q: key: %v", r, err)
		}
		out = append(out, storage.TagFilter{Key: key, Value: value})
	}
	return out, nil
}

// validateTagKey keeps keys short and to a safe label charset so they
// render and filter predictably.
func validateTagKey(key string) error {
	if key == "" {
		return errors.New("empty")
	}
	if len(key) > maxTagKeyLen {
		return errors.New("too long")
	}
	for _, r := range key {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '-' || r == '_' || r == '.' || r == ':' || r == '/'
		if !ok {
			return errors.New("only letters, digits and - _ . : /")
		}
	}
	return nil
}

// validateTagValue bounds the value and rejects control characters;
// an empty value is allowed (a bare key).
func validateTagValue(value string) error {
	if len(value) > maxTagValueLen {
		return errors.New("too long")
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return errors.New("has a control character")
		}
	}
	return nil
}

func noteView(n storage.HostNote) HostNoteView {
	return HostNoteView{Note: n.Note, UpdatedBy: n.UpdatedBy, UpdatedAtUnix: n.UpdatedAtUnix}
}

func tagViews(tags []storage.HostTag) []HostTagView {
	out := make([]HostTagView, 0, len(tags))
	for _, t := range tags {
		out = append(out, HostTagView{Key: t.Key, Value: t.Value, CreatedBy: t.CreatedBy, CreatedAtUnix: t.CreatedAtUnix})
	}
	return out
}
