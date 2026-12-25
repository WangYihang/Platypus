package alerts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The bots of WeCom and DingTalk groups take plain text, in which names
// from hosts have no markup to use. Both allow 20 messages a minute.

const (
	// wecomBytes is WeCom's limit of a whole text.
	wecomBytes = 2_048
	// dingtalkText is far below the 20,000 bytes a request may have.
	dingtalkText = 14_000
	// dingtalkKeyword starts each message, so that it can be the keyword
	// of a bot that asks for one.
	dingtalkKeyword = "Platypus"
)

// noMention breaks "@all" and WeCom's "<@name>".
var noMention = strings.NewReplacer("@", "@\u200b").Replace

// wecomWord also keeps a name from being a link.
var wecomWord = strings.NewReplacer("@", "@\u200b", "://", ":\u200b//").Replace

func sendWeCom(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	if len(m.hostsAbout) == 1 && m.hostsAbout[0].own == nil { // a card has no room for a text
		return w.sendBot(ctx, ChannelWeCom, settings[settingURL], m.aboutWeCom(), wecomError)
	}
	return w.sendBot(ctx, ChannelWeCom, settings[settingURL], textMessage(m.wecom()), wecomError)
}

func (m message) wecom() string {
	href, _ := m.link()
	head, tail := wecomWord(m.title())+"\n", "\n"+href
	const more = 60 // for "and 1 more, 1 in all"
	return head + m.text(wecomBytes-len(head)-len(tail)-more, wecomWord) + tail
}

func sendDingTalk(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	if m.hostsAbout != nil {
		return w.sendBot(ctx, ChannelDingTalk, dingtalkURL(settings, m.now), m.aboutDingTalk(), dingtalkError)
	}
	href, _ := m.link()
	text := dingtalkKeyword + ": " + noMention(m.title()) + "\n" + m.text(dingtalkText, noMention) + "\n" + href
	return w.sendBot(ctx, ChannelDingTalk, dingtalkURL(settings, m.now), textMessage(text), dingtalkError)
}

// dingtalkURL adds the signature to the URL, where DingTalk wants it.
func dingtalkURL(settings storage.ChannelSettings, now time.Time) string {
	raw, key := settings[settingURL], settings[settingSigningKey]
	u, err := url.Parse(raw)
	if err != nil || key == "" {
		return raw
	}
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + "\n" + key))
	q := u.Query()
	q.Set("timestamp", ts)
	q.Set("sign", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	u.RawQuery = q.Encode()
	return u.String()
}

func textMessage(text string) map[string]any {
	return map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}
}

// sendBot posts said, a message as both bots take it. They refuse a message with
// HTTP 200 and a code, which refusal explains.
func (w *Channels) sendBot(ctx context.Context, kind, url string, said map[string]any, refusal func(code int64, said string) *notify.SendError) error {
	body, err := json.Marshal(said)
	if err != nil {
		return errUnwritten
	}
	answer, err := w.clientFor(kind).Post(ctx, url, nil, body)
	if err != nil {
		return err
	}
	var a struct {
		Code *json.Number `json:"errcode"` // DingTalk documents it as a string too
		Said string       `json:"errmsg"`
	}
	if json.Unmarshal(answer, &a) != nil || a.Code == nil {
		return &notify.SendError{Reason: "the answer is not that of a group bot"}
	}
	code, err := a.Code.Int64()
	if err != nil {
		return &notify.SendError{Reason: "the answer is not that of a group bot"}
	}
	if code == 0 {
		return nil
	}
	return refusal(code, a.Said)
}

// botRefusal has the code, and what it means when that is known.
func botRefusal(service string, code int64, means string) *notify.SendError {
	if means != "" {
		means = ": " + means
	}
	return &notify.SendError{Reason: fmt.Sprintf("%s refused the message with code %d%s", service, code, means), Retry: code == -1}
}

func wecomError(code int64, _ string) *notify.SendError {
	means := ""
	switch code {
	case -1:
		means = "it is busy"
	case 45009:
		err := botRefusal("WeCom", code, "its limit of messages is reached")
		err.Retry, err.Wait = true, time.Minute
		return err
	case 93000:
		means = "the URL is wrong, or the bot was removed from the group"
	case 93001:
		means = "the group does not allow bots to write"
	case 93004:
		means = "the bot is turned off"
	}
	return botRefusal("WeCom", code, means)
}

// dingtalkRefusals are the reasons of code 310000, which a security
// setting of the bot causes, for what the answer contains.
var dingtalkRefusals = [][2]string{
	{"keyword", `the bot asks for a keyword that is not in the message: make "` + dingtalkKeyword + `" one of its keywords`},
	{"sign", "the signature is wrong: check the signing key"},
	{"timestamp", "the clock of the Platypus server is wrong"},
	{"whitelist", "the bot does not accept the IP address of the Platypus server"},
}

func dingtalkError(code int64, said string) *notify.SendError {
	means := ""
	switch code {
	case -1:
		means = "it is busy"
	case 410100, 130101:
		// DingTalk takes nothing for ten minutes then.
		err := botRefusal("DingTalk", code, "its limit of messages is reached")
		err.Retry, err.Wait = true, 10*time.Minute
		return err
	case 400101, 400106:
		means = "the URL is wrong, or the bot was removed from the group"
	case 400102:
		means = "the bot is turned off"
	case 400013:
		means = "the group does not exist any more"
	case 310000:
		means = "a security setting of the bot does not allow it"
		for _, r := range dingtalkRefusals {
			if strings.Contains(strings.ToLower(said), r[0]) {
				means = r[1]
				break
			}
		}
	case 430101, 430102, 430103, 430104:
		means = "it does not like the content"
	}
	return botRefusal("DingTalk", code, means)
}
