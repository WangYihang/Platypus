package alerts

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A channel of the server is told of all projects. A message of it that is
// about one of them reads as in a channel of that project; one about several
// has the name of the project in each line.

// place sets where m comes from: the project of ch, or those that a channel of
// the server tells of.
func (w *Channels) place(ctx context.Context, ch *storage.AlertChannel, m *message) error {
	m.root = w.WebURL() + "/projects"
	m.projects = map[string]*storage.Project{}
	ids := []string{ch.ProjectID}
	if m.server = ch.ProjectID == ""; m.server {
		ids = m.projectIDs()
	}
	for _, id := range ids {
		p, err := w.db.Projects().GetByID(ctx, id)
		if m.server && errors.Is(err, storage.ErrNotFound) { // deleted meanwhile
			continue
		}
		if err != nil {
			return err
		}
		m.projects[id] = p
	}
	m.project, m.web = &storage.Project{Name: wholeServer.In(ch.Language)}, m.root
	switch n := len(m.projects); n {
	case 0:
	case 1:
		for id, p := range m.projects {
			m.project, m.web = p, m.webOf(id)
		}
	default:
		m.project.Name = projectsWord.in(ch.Language, n)
	}
	return nil
}

func (m message) projectIDs() []string {
	seen := map[string]bool{"": true} // what has no project any more
	var ids []string
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, a := range m.listed {
		add(a.ProjectID)
	}
	for _, h := range m.hosts {
		add(h.ProjectID)
	}
	for _, e := range m.events {
		add(e.ProjectID)
	}
	return ids
}

func (m message) aboutSeveral() bool { return len(m.projects) > 1 }

// webOf is a project in the web UI.
func (m message) webOf(id string) string {
	if p := m.projects[id]; p != nil {
		return m.root + "/" + url.PathEscape(p.Slug)
	}
	return m.web
}

func (m message) nameOf(id string) string {
	if p := m.projects[id]; p != nil {
		return p.Name
	}
	return m.project.Name
}

// projectLabel is the name of the project of a line, "" when all lines have the
// same.
func (m message) projectLabel(id string) string {
	if !m.aboutSeveral() || m.projects[id] == nil {
		return ""
	}
	return oneLine(m.projects[id].Name, maxValue)
}

// placed is the line with its project behind its tag.
func (l line) placed() string {
	if l.project == "" {
		return l.text
	}
	if tag, rest, ok := strings.Cut(l.text, "] "); ok && strings.HasPrefix(tag, "[") {
		return tag + "] " + l.project + dot + rest
	}
	return l.project + dot + l.text
}

// jsonProject is in each alert, host and event of a channel of the server, and
// in the message of any other channel.
type jsonProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (m message) jsonProjectOf(id string) *jsonProject {
	if p := m.projects[id]; m.server && p != nil {
		return &jsonProject{p.ID, p.Name}
	}
	return nil
}

// SameAddress returns the channels that send to where ch does
// (storage.AlertsRepo.ChannelsLike), for mails to one of its recipients.
func (w *Channels) SameAddress(ctx context.Context, ch *storage.AlertChannel) ([]*storage.AlertChannel, error) {
	like, err := w.db.Alerts().ChannelsLike(ctx, ch)
	if err != nil {
		return nil, err
	}
	if ch.Kind == ChannelEmail {
		to := Recipients(ch.Target)
		return slices.DeleteFunc(like, func(o *storage.AlertChannel) bool {
			return !slices.ContainsFunc(Recipients(o.Target), func(r string) bool { return slices.Contains(to, r) })
		}), nil
	}
	var same []*storage.AlertChannel
	address, err := w.address(ctx, ch)
	for _, o := range like {
		if err != nil || address == "" {
			break
		}
		if o.Target != ch.Target {
			continue
		}
		var other string
		if other, err = w.address(ctx, o); other == address {
			same = append(same, o)
		}
	}
	return same, err
}

// address is where ch sends to, with its secrets: only to be compared. It is
// "" when the settings cannot be read.
func (w *Channels) address(ctx context.Context, ch *storage.AlertChannel) (string, error) {
	settings, err := w.db.Alerts().ChannelSettings(ctx, ch.ID)
	if errors.Is(err, storage.ErrChannelSettings) || errors.Is(err, storage.ErrNotFound) {
		return "", nil
	}
	parts := []string{strings.TrimRight(settings[settingURL], "/")}
	for _, name := range []string{settingTopic, settingToken, settingBotToken, settingChatID, settingTopicID, settingDeviceKey} {
		parts = append(parts, settings[name])
	}
	return strings.Join(parts, "\n"), err
}
