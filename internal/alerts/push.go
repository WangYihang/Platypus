package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Settings of push channels, besides the URL of the server.
const (
	settingTopic     = "topic"
	settingToken     = "token"
	settingDeviceKey = "device_key"
)

// Limits of the text of a push, in bytes: ntfy makes a file of more than
// 4,096, and all of a push to an iPhone, which Bark sends, has 4 KB.
const (
	pushText = 3_500
	barkText = 2_500
)

type settingFormat struct {
	valid *regexp.Regexp
	is    string
}

var onOff = settingFormat{regexp.MustCompile(`^true$`), `"true", or "" for off`}

// settingFormats are what settings must look like, such as those that go
// into URLs and headers.
var settingFormats = map[string]settingFormat{
	settingTopic:        {regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`), "1 to 64 letters, digits, - and _"},
	settingToken:        {regexp.MustCompile(`^[!-~]{1,500}$`), "a token without spaces"},
	settingDeviceKey:    {regexp.MustCompile(`^[-_A-Za-z0-9]{1,200}$`), "the key that the Bark app shows"},
	SettingHostDetails:  onOff,
	SettingWeeklyReport: onOff,
	SettingAddresses:    onOff,
	SettingPeople:       onOff,
	SettingNote:         onOff,
}

// priority is what a push service calls the severities.
type priority[T any] struct{ critical, high, medium, low T }

// of returns that of the worst alert that is new or that nobody has any more. Hosts that went offline
// are as bad as the alert of that is by default, and an opened terminal
// should be seen too.
func (p priority[T]) of(m message) T {
	worst := ""
	for _, a := range m.listed {
		if (a.Event == storage.AlertEventOpened || a.Event == storage.AlertEventReleased) &&
			(worst == "" || slices.Index(Severities, a.Severity) < slices.Index(Severities, worst)) {
			worst = a.Severity
		}
	}
	switch {
	case worst == storage.SeverityCritical:
		return p.critical
	case worst == storage.SeverityHigh, m.urgentAccount():
		return p.high
	case worst == storage.SeverityMedium, m.hostsAll.Offline > 0, m.has(storage.EventTerminalOpened), m.accounts() > 0, m.test != nil:
		return p.medium
	}
	return p.low
}

var (
	ntfyPriority   = priority[int]{5, 4, 3, 2}
	gotifyPriority = priority[int]{10, 8, 5, 2}
	// Bark's critical rings also when the phone is silent, timeSensitive
	// shows also when it is not to be disturbed, passive only lists it.
	barkLevel = priority[string]{"critical", "timeSensitive", "active", "passive"}
)

// checkNtfy refuses the URL of a topic: the server would take our JSON for
// the text of the message there.
func checkNtfy(ctx context.Context, w *Channels, changed storage.ChannelSettings) (string, error) {
	if u, err := url.Parse(changed[settingURL]); err == nil && strings.Trim(u.Path, "/") != "" {
		return "", errors.New("url must be the server alone, such as https://ntfy.sh; the topic is a setting of its own")
	}
	return checkURL(ChannelNtfy)(ctx, w, changed)
}

func sendNtfy(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	m.brief = true
	href, _ := m.link()
	header := http.Header{}
	if token := settings[settingToken]; token != "" {
		header.Set("Authorization", "Bearer "+token)
	}
	return w.push(ctx, ChannelNtfy, settings[settingURL], "", header, map[string]any{
		"topic": settings[settingTopic], "title": m.title(), "message": m.text(pushText, plain),
		"priority": ntfyPriority.of(m), "click": href,
	})
}

func sendGotify(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	m.brief = true
	href, _ := m.link()
	return w.push(ctx, ChannelGotify, settings[settingURL], "message", http.Header{"X-Gotify-Key": {settings[settingToken]}}, map[string]any{
		"title": m.title(), "message": m.text(pushText, plain), "priority": gotifyPriority.of(m),
		"extras": map[string]any{"client::notification": map[string]any{"click": map[string]string{"url": href}}},
	})
}

func sendBark(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	m.brief = true
	href, _ := m.link()
	return w.push(ctx, ChannelBark, settings[settingURL], "push", nil, map[string]any{
		"device_key": settings[settingDeviceKey], "title": m.title(), "body": m.text(barkText, plain),
		"level": barkLevel.of(m), "group": "Platypus", "url": href,
	})
}

// push posts v to path at a server, which answers errors with their HTTP
// status.
func (w *Channels) push(ctx context.Context, kind, server, path string, header http.Header, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return errUnwritten
	}
	_, err = w.clientFor(kind).Post(ctx, strings.TrimRight(server, "/")+"/"+path, header, body)
	var failed *notify.SendError
	if !errors.As(err, &failed) {
		return err
	}
	switch {
	case failed.Status == http.StatusUnauthorized, failed.Status == http.StatusForbidden:
		failed.Reason += ": it refused the token, or wants one"
	case kind == ChannelBark && (failed.Status == http.StatusBadRequest || failed.Status == http.StatusGone):
		failed.Reason += string(AdviceDeviceKey)
	}
	return failed
}

// discordChars is Discord's limit of a message.
const discordChars = 2_000

// sendDiscord uses Discord's own format. The Slack format, which it takes
// at /slack, cannot turn mentions off or keep names from being markup.
func sendDiscord(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	said := map[string]any{"allowed_mentions": map[string]any{"parse": []string{}}}
	if m.hostsAbout != nil {
		said["embeds"] = m.aboutDiscord()
	} else {
		said["content"], said["flags"] = m.discord(), 1<<2 // no preview of the link
	}
	body, err := json.Marshal(said)
	if err != nil {
		return errUnwritten
	}
	_, err = w.clientFor(ChannelDiscord).Post(ctx, discordURL(settings[settingURL]), nil, body)
	return err
}

// discordURL drops the /slack or /github of a URL for other formats.
func discordURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	path := strings.TrimRight(u.Path, "/")
	u.Path, u.RawPath = strings.TrimSuffix(strings.TrimSuffix(path, "/slack"), "/github"), ""
	return u.String()
}

var (
	discordTitle = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, "[", `\[`, "<", `\<`, ">", `\>`, "#", `\#`, "@", "@\u200b", "://", ":\u200b//").Replace
	// discordCode keeps a name within its block of code.
	discordCode = strings.NewReplacer("`", "`\u200b").Replace
)

func (m message) discord() string {
	href, _ := m.link()
	if m.summary != nil { // a block of code would have no links
		head, tail := "**"+discordTitle(m.title())+"**\n", "\n"+href
		return head + m.text(discordChars-len(head)-len(tail), discordTitle) + tail
	}
	head, tail := "**"+discordTitle(m.title())+"**\n```\n", "\n```\n"+href
	const more = 60 // for "and 1 more, 1 in all"
	return head + m.text(discordChars-len(head)-len(tail)-more, discordCode) + tail
}
