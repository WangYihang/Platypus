package operations

import (
	"context"
	"errors"
	"slices"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// The template of a channel for messages about one host, and its preview.

// PreviewHostMessageFields are the parts of a channel, as it is being edited, that
// a message about a host depends on.
type PreviewHostMessageFields struct {
	// HostTemplate is absent for the built-in message.
	HostTemplate *storage.HostTemplate `json:"host_template,omitempty"`
	Language     string                `json:"language" enums:"en-US,zh-CN"`
	TimeZone     string                `json:"time_zone"`
	Addresses    bool                  `json:"addresses,omitempty"`
	People       bool                  `json:"people,omitempty"`
	Note         bool                  `json:"note,omitempty"`
	// HostID is absent for an example.
	HostID string `json:"host_id,omitempty"`
	// Online is whether the host goes online or offline in the message.
	Online bool `json:"online"`
}

// PreviewHostMessageRequest asks what a channel would say of a host.
type PreviewHostMessageRequest struct {
	Project string
	PreviewHostMessageFields
}

func (r *PreviewHostMessageRequest) scope() Scope { return Scope{Project: r.Project} }

func (s *Service) previewHostMessage(ctx context.Context, c *Call, req *PreviewHostMessageRequest) (*alerts.HostPreview, error) {
	if s.channels == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "channels are not available on this server")
	}
	language, known := translate.Parse(req.Language)
	if !known {
		return nil, Errorf(apierror.CodeInvalidArgument, "language must be %s or %s", translate.English, translate.Chinese)
	}
	if err := schedule.CheckZone(req.TimeZone); err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%v", err)
	}
	settings := storage.ChannelSettings{}
	for name, on := range map[string]bool{alerts.SettingAddresses: req.Addresses, alerts.SettingPeople: req.People, alerts.SettingNote: req.Note} {
		if on {
			settings[name] = "true"
		}
	}
	ch := &storage.AlertChannel{ProjectID: c.Resource.ProjectID, Language: language, TimeZone: req.TimeZone}
	if req.HostTemplate != nil {
		ch.HostTemplate = *req.HostTemplate
	}
	host, err := s.previewedHost(ctx, c, req.HostID, settings)
	if err != nil {
		return nil, err
	}
	out, err := s.channels.PreviewHost(ctx, ch, settings, host, req.Online)
	if err != nil {
		return nil, lookupError(err, "host", "preview message")
	}
	return out, nil
}

// previewedHost is the host id, of which the caller may read what the preview
// says, or nil for "".
func (s *Service) previewedHost(ctx context.Context, c *Call, id string, settings storage.ChannelSettings) (*storage.Host, error) {
	if id == "" {
		return nil, nil
	}
	if err := s.mayTellHosts(ctx, c, "host_id"); err != nil {
		return nil, err
	}
	if settings[alerts.SettingPeople] != "" {
		if err := s.mayTell(ctx, c, authz.ActivityRead, alerts.SettingPeople); err != nil {
			return nil, err
		}
	}
	host, err := s.db.Hosts().GetByID(ctx, id)
	if err == nil && c.Resource.ProjectID != "" && host.ProjectID != c.Resource.ProjectID {
		err = storage.ErrNotFound
	}
	if err != nil {
		return nil, lookupError(err, "host", "read host")
	}
	return host, nil
}

// applyTemplate sets the template of w, and checks it again when the settings
// that its fields need change.
func applyTemplate(f *AlertChannelFields, w *storage.AlertChannel) error {
	if f.HostTemplate != nil {
		w.HostTemplate = *f.HostTemplate
	}
	if w.HostTemplate == (storage.HostTemplate{}) {
		return nil
	}
	if w.Kind == alerts.ChannelJSON {
		return Errorf(apierror.CodeInvalidArgument, "host_template: the messages of json channels are for programs and have none")
	}
	err := alerts.CheckTemplate(w.HostTemplate, func(name string) bool {
		if v, changed := f.Settings[name]; changed {
			return v != ""
		}
		return slices.Contains(w.Settings, name)
	})
	if problem, ok := errors.AsType[*alerts.TemplateProblem](err); ok {
		return Errorf(apierror.CodeInvalidArgument, "%v", problem)
	}
	return err
}
