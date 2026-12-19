package notify

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"text/template"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	defaultPresenceTitleTemplate = `{{if .Online}}[Platypus] 主机上线{{else}}[Platypus] 主机下线{{end}}`

	defaultPresenceBodyTemplate = `主机: {{.Host}}{{if .Project}}
项目: {{.Project}}{{end}}{{if .System}}
系统: {{.System}}{{end}}{{if .CurrentUser}}
用户: {{.CurrentUser}}{{end}}{{if .PrimaryIP}}
IP: {{.PrimaryIP}}{{end}}{{if and .PublicAddress (ne .PublicAddress .PrimaryIP)}}
公网 IP: {{.PublicAddress}}{{end}}{{if and (not .Online) .LastSeenText}}
最后在线: {{.LastSeenText}}{{end}}
时间: {{.AtText}}`
)

// HostPresenceConfig customizes host online/offline notifications.
// Empty template fields use the built-in Chinese defaults; an empty
// WebURL disables the host link.
type HostPresenceConfig struct {
	WebURL        string
	TitleTemplate string
	BodyTemplate  string
}

// HostPresenceTemplateData is the data passed to the title and body
// text/templates. Raw fields mirror the host row; Host, Project,
// System, PublicAddress and the *Text fields are pre-formatted for
// convenient templates.
type HostPresenceTemplateData struct {
	Event  string
	Online bool

	Host         string
	HostID       string
	Hostname     string
	PrimaryAlias string

	Project     string
	ProjectID   string
	ProjectName string
	ProjectSlug string

	System          string
	OS              string
	Arch            string
	Platform        string
	PlatformVersion string
	CurrentUser     string

	PrimaryIP     string
	EgressIP      string
	PublicIP      string
	PublicIPv4    string
	PublicIPv6    string
	PublicAddress string

	At           time.Time
	AtText       string
	LastSeenAt   time.Time
	LastSeenText string

	URL string
}

// presenceTemplates holds the parsed title/body templates for host
// presence notifications.
type presenceTemplates struct {
	title *template.Template
	body  *template.Template
}

// ValidatePresenceTemplates checks that both templates parse and can
// render for an online and an offline host, so unknown fields and bad
// syntax fail at configuration time rather than when a host changes.
func ValidatePresenceTemplates(titleSrc, bodySrc string) error {
	_, err := parsePresenceTemplates(titleSrc, bodySrc)
	return err
}

func parsePresenceTemplates(titleSrc, bodySrc string) (*presenceTemplates, error) {
	titleSrc = strings.TrimSpace(titleSrc)
	if titleSrc == "" {
		titleSrc = defaultPresenceTitleTemplate
	}
	bodySrc = strings.TrimSpace(bodySrc)
	if bodySrc == "" {
		bodySrc = defaultPresenceBodyTemplate
	}
	title, err := template.New("title").Option("missingkey=error").Parse(titleSrc)
	if err != nil {
		return nil, fmt.Errorf("title template: %w", err)
	}
	body, err := template.New("body").Option("missingkey=error").Parse(bodySrc)
	if err != nil {
		return nil, fmt.Errorf("body template: %w", err)
	}
	tmpls := &presenceTemplates{title: title, body: body}
	for _, online := range []bool{true, false} {
		if _, _, err := tmpls.renderData(samplePresenceData(online)); err != nil {
			return nil, err
		}
	}
	return tmpls, nil
}

func (t *presenceTemplates) renderData(data HostPresenceTemplateData) (string, string, error) {
	var title, body bytes.Buffer
	if err := t.title.Execute(&title, data); err != nil {
		return "", "", fmt.Errorf("title template: %w", err)
	}
	if err := t.body.Execute(&body, data); err != nil {
		return "", "", fmt.Errorf("body template: %w", err)
	}
	return strings.TrimSpace(title.String()), strings.TrimSpace(body.String()), nil
}

func (t *presenceTemplates) render(h storage.HostPresence, online bool, now time.Time, webURL string) (Notification, error) {
	data := buildHostPresenceTemplateData(h, online, now)
	data.URL = hostPresenceURL(webURL, h.ProjectSlug, h.ID)
	title, body, err := t.renderData(data)
	if err != nil {
		return Notification{}, err
	}
	if title == "" {
		title = hostPresenceDefaultTitle(online)
	}
	event := EventHostOffline
	if online {
		event = EventHostOnline
	}
	return Notification{
		Event: event,
		Title: title,
		Body:  body,
		URL:   data.URL,
		At:    now.UTC(),
	}, nil
}

func hostPresenceDefaultTitle(online bool) string {
	if online {
		return "[Platypus] 主机上线"
	}
	return "[Platypus] 主机下线"
}

func buildHostPresenceTemplateData(h storage.HostPresence, online bool, now time.Time) HostPresenceTemplateData {
	event := EventHostOffline
	if online {
		event = EventHostOnline
	}
	lastSeenText := ""
	if !h.LastSeenAt.IsZero() {
		lastSeenText = formatNotifyTime(h.LastSeenAt)
	}
	return HostPresenceTemplateData{
		Event:           event,
		Online:          online,
		Host:            hostPresenceName(h),
		HostID:          h.ID,
		Hostname:        h.Hostname,
		PrimaryAlias:    h.PrimaryAlias,
		Project:         hostPresenceProject(h),
		ProjectID:       h.ProjectID,
		ProjectName:     h.ProjectName,
		ProjectSlug:     h.ProjectSlug,
		System:          hostPresenceSystem(h),
		OS:              h.OS,
		Arch:            h.Arch,
		Platform:        h.Platform,
		PlatformVersion: h.PlatformVersion,
		CurrentUser:     h.CurrentUser,
		PrimaryIP:       h.PrimaryIP,
		EgressIP:        h.EgressIP,
		PublicIP:        h.PublicIP,
		PublicIPv4:      h.PublicIPv4,
		PublicIPv6:      h.PublicIPv6,
		PublicAddress:   hostPresencePublicIP(h),
		At:              now.UTC(),
		AtText:          formatNotifyTime(now),
		LastSeenAt:      h.LastSeenAt,
		LastSeenText:    lastSeenText,
	}
}

func samplePresenceData(online bool) HostPresenceTemplateData {
	at := time.Unix(1700000000, 0).UTC()
	event := EventHostOffline
	if online {
		event = EventHostOnline
	}
	return HostPresenceTemplateData{
		Event:           event,
		Online:          online,
		Host:            "prod-web (web-01)",
		HostID:          "host-1",
		Hostname:        "web-01",
		PrimaryAlias:    "prod-web",
		Project:         "Default (default)",
		ProjectID:       "default",
		ProjectName:     "Default",
		ProjectSlug:     "default",
		System:          "ubuntu 24.04 / amd64",
		OS:              "linux",
		Arch:            "amd64",
		Platform:        "ubuntu",
		PlatformVersion: "24.04",
		CurrentUser:     "root",
		PrimaryIP:       "192.168.1.10",
		EgressIP:        "198.51.100.4",
		PublicIP:        "203.0.113.8",
		PublicIPv4:      "203.0.113.8",
		PublicIPv6:      "2001:db8::8",
		PublicAddress:   "203.0.113.8",
		At:              at,
		AtText:          formatNotifyTime(at),
		LastSeenAt:      at,
		LastSeenText:    formatNotifyTime(at),
		URL:             "https://platypus.example.com/projects/default/hosts/host-1/files",
	}
}

func hostPresenceURL(base, projectSlug, hostID string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" || projectSlug == "" || hostID == "" {
		return ""
	}
	return base + "/projects/" + url.PathEscape(projectSlug) + "/hosts/" + url.PathEscape(hostID) + "/files"
}

func hostPresenceName(h storage.HostPresence) string {
	switch {
	case h.PrimaryAlias != "" && h.Hostname != "" && h.PrimaryAlias != h.Hostname:
		return h.PrimaryAlias + " (" + h.Hostname + ")"
	case h.Hostname != "":
		return h.Hostname
	case h.PrimaryAlias != "":
		return h.PrimaryAlias
	default:
		return h.ID
	}
}

func hostPresenceProject(h storage.HostPresence) string {
	switch {
	case h.ProjectName != "" && h.ProjectSlug != "" && h.ProjectName != h.ProjectSlug:
		return h.ProjectName + " (" + h.ProjectSlug + ")"
	case h.ProjectSlug != "":
		return h.ProjectSlug
	case h.ProjectName != "":
		return h.ProjectName
	default:
		return h.ProjectID
	}
}

func hostPresenceSystem(h storage.HostPresence) string {
	base := h.Platform
	if base == "" {
		base = h.OS
	}
	if h.PlatformVersion != "" {
		base = strings.TrimSpace(base + " " + h.PlatformVersion)
	}
	if h.Arch != "" {
		if base != "" {
			base += " / " + h.Arch
		} else {
			base = h.Arch
		}
	}
	return base
}

func hostPresencePublicIP(h storage.HostPresence) string {
	switch {
	case h.PublicIPv4 != "":
		return h.PublicIPv4
	case h.PublicIPv6 != "":
		return h.PublicIPv6
	case h.PublicIP != "":
		return h.PublicIP
	default:
		return h.EgressIP
	}
}

func formatNotifyTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05") + " UTC"
}
