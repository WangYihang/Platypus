package alerts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// Kinds of channels.
const (
	ChannelJSON     = "json"
	ChannelSlack    = "slack"
	ChannelFeishu   = "feishu"
	ChannelTelegram = "telegram"
	ChannelWeCom    = "wecom"
	ChannelDingTalk = "dingtalk"
	ChannelEmail    = "email"
	ChannelNtfy     = "ntfy"
	ChannelGotify   = "gotify"
	ChannelBark     = "bark"
	ChannelDiscord  = "discord"
)

// Settings of the kinds.
const (
	settingURL        = "url"
	settingSigningKey = "signing_key"
	// SettingHostDetails is "true" when messages have what is known about
	// their hosts (HostDetails).
	SettingHostDetails = "host_details"
	// SettingWeeklyReport is "true" when the weekly summary has its PDF.
	SettingWeeklyReport = "weekly_report"
)

const maxSigningKey = 256

// channelKind is a way to send alerts. What all share, such as retries,
// is in Channels and storage.AlertsRepo. notify.ServiceHosts has its hosts,
// but for email, which goes to the mail server.
type channelKind struct {
	// settings are the names of what the kind can be told and whether it
	// must be.
	settings map[string]bool
	// spacing is the least time between two messages.
	spacing time.Duration
	// check returns where the settings send to, as it may be shown, "" when
	// they do not say. They are the changed ones only.
	check func(ctx context.Context, w *Channels, changed storage.ChannelSettings) (target string, err error)
	// send sends m. Its error is a notify.SendError.
	send func(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error
}

var channelKinds = map[string]channelKind{
	ChannelJSON:     {withAbout(map[string]bool{settingURL: true, settingSigningKey: false, SettingHostDetails: false}), 30 * time.Second, checkURL(ChannelJSON), sendJSON},
	ChannelSlack:    {withAbout(map[string]bool{settingURL: true}), 30 * time.Second, checkURL(ChannelSlack), sendSlack},
	ChannelFeishu:   {withAbout(map[string]bool{settingURL: true, settingSigningKey: false}), 30 * time.Second, checkURL(ChannelFeishu), sendFeishu},
	ChannelTelegram: {withAbout(map[string]bool{settingBotToken: true, settingChatID: true, settingTopicID: false}), 30 * time.Second, checkTelegram, sendTelegram},
	ChannelWeCom:    {withAbout(map[string]bool{settingURL: true}), 30 * time.Second, checkURL(ChannelWeCom), sendWeCom},
	ChannelDingTalk: {withAbout(map[string]bool{settingURL: true, settingSigningKey: false}), 30 * time.Second, checkURL(ChannelDingTalk), sendDingTalk},
	ChannelEmail:    {withAbout(map[string]bool{settingRecipients: true, SettingWeeklyReport: false}), emailSpacing, checkEmail, sendEmail},
	ChannelNtfy:     {withAbout(map[string]bool{settingURL: true, settingTopic: true, settingToken: false}), 30 * time.Second, checkNtfy, sendNtfy},
	ChannelGotify:   {withAbout(map[string]bool{settingURL: true, settingToken: true}), 30 * time.Second, checkURL(ChannelGotify), sendGotify},
	ChannelBark:     {withAbout(map[string]bool{settingURL: true, settingDeviceKey: true}), 30 * time.Second, checkURL(ChannelBark), sendBark},
	ChannelDiscord:  {withAbout(map[string]bool{settingURL: true}), 30 * time.Second, checkURL(ChannelDiscord), sendDiscord},
}

// withAbout adds what a message may say about hosts to the settings of a kind.
func withAbout(settings map[string]bool) map[string]bool {
	for _, name := range []string{SettingAddresses, SettingPeople, SettingNote} {
		settings[name] = false
	}
	return settings
}

// says has the settings that are about what messages have. All others name where
// they go, or open it.
var says = map[string]bool{SettingHostDetails: true, SettingWeeklyReport: true, SettingAddresses: true, SettingPeople: true, SettingNote: true}

// AddressChanged reports whether changed gives a channel with the settings
// stored another address, or another key for it.
func AddressChanged(stored, changed storage.ChannelSettings) bool {
	for name, value := range changed {
		if !says[name] && value != stored[name] {
			return true
		}
	}
	return false
}

// ChannelKinds returns the kinds, sorted.
func ChannelKinds() []string { return slices.Sorted(maps.Keys(channelKinds)) }

// Unavailable returns the kinds that this server cannot send to, and why.
func (w *Channels) Unavailable() map[string]string {
	if w.SMTP == nil {
		return map[string]string{ChannelEmail: noMailServer}
	}
	return map[string]string{}
}

// CheckNew trims and checks the settings of a new channel and returns its
// target. The error is for the user.
func (w *Channels) CheckNew(ctx context.Context, kind string, settings storage.ChannelSettings) (target string, err error) {
	if reason := w.Unavailable()[kind]; reason != "" {
		return "", errors.New(reason)
	}
	for _, name := range slices.Sorted(maps.Keys(channelKinds[kind].settings)) {
		if channelKinds[kind].settings[name] && settings[name] == "" {
			return "", fmt.Errorf("%s is required", name)
		}
	}
	target, err = w.CheckChange(ctx, kind, settings)
	// The names that are stored say what a channel has.
	maps.DeleteFunc(settings, func(_, value string) bool { return value == "" })
	return target, err
}

// CheckChange is CheckNew for settings to change, of which "" removes one.
// The target is "" when it stays.
func (w *Channels) CheckChange(ctx context.Context, kind string, changed storage.ChannelSettings) (target string, err error) {
	k, ok := channelKinds[kind]
	if !ok {
		return "", fmt.Errorf("kind %q is not one of %s", kind, strings.Join(ChannelKinds(), ", "))
	}
	for name, value := range changed {
		required, known := k.settings[name]
		if !known {
			return "", fmt.Errorf("%s channels have no setting %q", kind, name)
		}
		changed[name] = strings.TrimSpace(value)
		if required && changed[name] == "" {
			return "", fmt.Errorf("%s is required", name)
		}
		if s, ok := settingFormats[name]; ok && changed[name] != "" && !s.valid.MatchString(changed[name]) {
			return "", fmt.Errorf("%s must be %s", name, s.is)
		}
	}
	return k.check(ctx, w, changed)
}

func checkURL(kind string) func(context.Context, *Channels, storage.ChannelSettings) (string, error) {
	return func(ctx context.Context, w *Channels, changed storage.ChannelSettings) (string, error) {
		if utf8.RuneCountInString(changed[settingSigningKey]) > maxSigningKey {
			return "", fmt.Errorf("signing_key is longer than %d characters", maxSigningKey)
		}
		if changed[settingURL] == "" {
			return "", nil
		}
		return w.clientFor(kind).CheckURL(ctx, changed[settingURL])
	}
}

// Headers of a webhook message. The signature is "sha256=" and the hex
// HMAC-SHA256, keyed by the signing key, of the timestamp (Unix seconds),
// a dot and the body.
const (
	HeaderDelivery  = "X-Platypus-Delivery"
	HeaderTimestamp = "X-Platypus-Timestamp"
	HeaderSignature = "X-Platypus-Signature"
)

func sendJSON(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	m.language = translate.English // it is for programs
	m.listed, m.hosts = m.listed[:min(len(m.listed), maxListed)], m.hosts[:min(len(m.hosts), maxListed)]
	if settings[SettingHostDetails] != "" {
		var err error
		if m.details, err = w.hostDetails(ctx, settings, m); err != nil {
			return &notify.SendError{Reason: "the details of the hosts could not be read", Retry: true}
		}
	}
	body, err := json.Marshal(m.json())
	if err != nil {
		return errUnwritten
	}
	header := http.Header{}
	if m.delivery != "" {
		header.Set(HeaderDelivery, m.delivery)
	}
	sign(header, settings[settingSigningKey], m.now, body)
	_, err = w.clientFor(ChannelJSON).Post(ctx, settings[settingURL], header, body)
	return err
}

var errUnwritten = &notify.SendError{Reason: "the message could not be written"}

func sign(header http.Header, key string, now time.Time, body []byte) {
	ts := strconv.FormatInt(now.Unix(), 10)
	header.Set(HeaderTimestamp, ts)
	if key == "" {
		return
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	header.Set(HeaderSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
}

// Limits of the text of a message, in bytes: a Slack text is best kept
// short, Discord, which takes the Slack format too, refuses more than 2,000
// characters, and a Feishu request may have 20 KB.
const (
	slackText   = 12_000
	discordText = 1_800
	feishuText  = 14_000
)

func sendSlack(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	host := ""
	if u, err := url.Parse(settings[settingURL]); err == nil {
		host = u.Hostname()
	}
	said := map[string]any{"text": m.slack(host)}
	if m.hostsAbout != nil && host == slackHost {
		// The text is for notifications then.
		said["text"], said["blocks"] = slackClean(m.title()), m.aboutSlack()
	}
	body, err := json.Marshal(said)
	if err != nil {
		return errUnwritten
	}
	_, err = w.clientFor(ChannelSlack).Post(ctx, settings[settingURL], nil, body)
	return err
}

// slackClean keeps names that come from hosts from being read as markup
// or, by receivers that look like Slack, as a mention of everyone.
var slackClean = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "@", "@\u200b", "://", ":\u200b//").Replace

func (m message) slack(host string) string {
	limit := slackText
	if host == "discord.com" || host == "discordapp.com" {
		limit = discordText
	}
	href, _ := m.link()
	return slackClean(m.title()) + "\n" + m.text(limit, slackClean) + "\n" + href
}

func sendFeishu(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	card := m.feishu()
	switch {
	case m.hostsAbout != nil:
		card = m.aboutFeishu()
	case m.account != nil:
		card = m.account.feishu(viewActivity.In(m.language))
	}
	body, err := card.Encode(settings[settingSigningKey], m.now)
	if err != nil {
		return errUnwritten
	}
	answer, err := w.clientFor(ChannelFeishu).Post(ctx, settings[settingURL], nil, body)
	if err != nil {
		return err
	}
	return feishuError(answer)
}

func (m message) feishu() notify.FeishuCard {
	card := notify.FeishuCard{Title: noLink(m.title()), Colour: "blue", Sections: []string{m.text(feishuText, noLink)}, Plain: true}
	if href, label := m.link(); href != "" {
		card.Buttons = []notify.FeishuLink{{Text: label, URL: href}}
	}
	return card
}

// feishuError reads the answer of a Feishu bot, which refuses a message
// with HTTP 200 and a code.
func feishuError(answer []byte) error {
	code, _, err := notify.FeishuResult(answer)
	if err != nil {
		return &notify.SendError{Reason: "the answer is not that of a Feishu bot"}
	}
	switch code {
	case 0:
		return nil
	case 11232: // too many messages
		return &notify.SendError{Reason: "Feishu's rate limit for messages is reached", Retry: true}
	case 19021:
		return &notify.SendError{Reason: "Feishu refused the signature" + string(AdviceSigningKey)}
	}
	return &notify.SendError{Reason: fmt.Sprintf("Feishu refused the message with code %d", code)}
}
