package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Settings of Telegram channels, besides the bot token.
const (
	settingBotToken = "bot_token"
	settingChatID   = "chat_id"
	settingTopicID  = "topic_id"
)

// DefaultTelegramAPI is where Telegram serves bots.
const DefaultTelegramAPI = "https://api.telegram.org"

// telegramText keeps a message below Telegram's limit of 4,096 characters,
// also when each is one byte.
const telegramText = 3_500

var (
	// The token is a part of the URL, so nothing else may get in with it.
	telegramToken = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{20,100}$`)
	telegramChat  = regexp.MustCompile(`^(-?[1-9][0-9]{0,19}|@[A-Za-z][A-Za-z0-9_]{3,31})$`)
	telegramTopic = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
)

func checkTelegram(_ context.Context, _ *Channels, changed storage.ChannelSettings) (string, error) {
	if v := changed[settingBotToken]; v != "" && !telegramToken.MatchString(v) {
		return "", errors.New("bot_token is not a token of a bot, which is a number, a colon and letters")
	}
	if v := changed[settingChatID]; v != "" && !telegramChat.MatchString(v) {
		return "", errors.New("chat_id must be a number, such as -1001234567890, or the @name of a public group or channel")
	}
	if v := changed[settingTopicID]; v != "" && !telegramTopic.MatchString(v) {
		return "", errors.New("topic_id must be a number")
	}
	return changed[settingChatID], nil
}

// telegramMessage is the request of sendMessage.
type telegramMessage struct {
	ChatID    string            `json:"chat_id"`
	TopicID   int               `json:"message_thread_id,omitempty"`
	Text      string            `json:"text"`
	ParseMode string            `json:"parse_mode"`
	Buttons   *telegramKeyboard `json:"reply_markup,omitempty"`
	Preview   struct {
		Disabled bool `json:"is_disabled"`
	} `json:"link_preview_options"`
}

func sendTelegram(ctx context.Context, w *Channels, settings storage.ChannelSettings, m message) error {
	req := telegramMessage{ChatID: settings[settingChatID], Text: m.telegram(), ParseMode: "HTML"}
	req.TopicID, _ = strconv.Atoi(settings[settingTopicID]) // 0 for none
	req.Preview.Disabled = true
	if m.hostsAbout != nil {
		req.Text, req.Buttons = m.aboutTelegram(), m.telegramButtons()
	}
	client, api := w.clientFor(ChannelTelegram), DefaultTelegramAPI
	if w.TelegramAPI != "" {
		client, api = client.Trusting(), w.TelegramAPI
	}
	post := func() error {
		body, err := json.Marshal(req)
		if err != nil {
			return errUnwritten
		}
		answer, err := client.Post(ctx, strings.TrimRight(api, "/")+"/bot"+settings[settingBotToken]+"/sendMessage", nil, body)
		return telegramError(answer, err)
	}
	err := post()
	if errors.Is(err, errTelegramButton) { // it may not take a private address
		href, _ := m.link()
		req.Text, req.Buttons = req.Text+"\n\n"+html.EscapeString(href), nil
		err = post()
	}
	return err
}

// errTelegramButton is only for sendTelegram.
var errTelegramButton = &notify.SendError{Reason: "Telegram refused the link of a button"}

// telegram is m in Telegram's HTML. What hosts are named stays within
// <pre>, where Telegram makes no links or mentions of it.
func (m message) telegram() string {
	href, _ := m.link()
	if m.summary != nil { // <pre> would have no links
		code := func(s string) string { return "<code>" + html.EscapeString(s) + "</code>" }
		return "<b>" + html.EscapeString(m.title()) + "</b>\n" + m.text(telegramText, code) + "\n" + html.EscapeString(href)
	}
	return "<b>" + html.EscapeString(m.title()) + "</b>\n<pre>" + m.text(telegramText, html.EscapeString) + "</pre>\n" + html.EscapeString(href)
}

// telegramAnswer is what the Bot API says, with any HTTP status.
type telegramAnswer struct {
	OK          bool   `json:"ok"`
	Code        int    `json:"error_code"`
	Description string `json:"description"`
	Parameters  struct {
		RetryAfter int64 `json:"retry_after"`
		NewChatID  int64 `json:"migrate_to_chat_id"`
	} `json:"parameters"`
}

// telegramError reads the outcome of Post.
func telegramError(answer []byte, err error) error {
	if failed, ok := errors.AsType[*notify.SendError](err); ok {
		if failed.Status == 0 {
			return err
		}
		answer = failed.Answer
	}
	var a telegramAnswer
	_ = json.Unmarshal(answer, &a)
	switch {
	case a.Code == http.StatusBadRequest && strings.Contains(a.Description, "BUTTON_"):
		return errTelegramButton
	case a.Code != 0:
		return a.refusal()
	case err != nil:
		return err
	case !a.OK:
		return &notify.SendError{Reason: "the answer is not that of Telegram's Bot API"}
	}
	return nil
}

const (
	telegramNoToken = "Telegram does not know the bot token"
	telegramNoRight = "the bot may not write to the chat: it is not a member, was removed or blocked, or lacks the right"
)

// telegramReasons are the reasons for what descriptions contain.
var telegramReasons = [][2]string{
	{"chat not found", "Telegram does not find the chat: check the chat id, and that the bot was added to it or was sent /start"},
	{"thread not found", "the chat has no such topic"},
	{"not enough rights", telegramNoRight},
	{"administrator rights", telegramNoRight},
}

// refusal says why Telegram refused a message. The description is matched
// and not passed on: the operator can name another server.
func (a telegramAnswer) refusal() *notify.SendError {
	out := &notify.SendError{Status: a.Code, Retry: a.Code >= 500, Reason: fmt.Sprintf("Telegram refused the message with code %d", a.Code)}
	switch a.Code {
	case http.StatusTooManyRequests:
		out.Retry, out.Wait = true, notify.CapWait(time.Duration(a.Parameters.RetryAfter)*time.Second)
		out.Reason = "Telegram's limit of messages is reached"
		return out
	case http.StatusUnauthorized, http.StatusNotFound:
		out.Reason = telegramNoToken
	case http.StatusForbidden:
		out.Reason = telegramNoRight
	}
	for _, r := range telegramReasons {
		if strings.Contains(strings.ToLower(a.Description), r[0]) {
			out.Reason = r[1]
		}
	}
	if id := a.Parameters.NewChatID; id != 0 {
		out.Reason = fmt.Sprintf("the group has a new chat id: %d", id)
	}
	return out
}
