package notify

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/translate"
)

// FeishuWebhook posts notifications to a Feishu/Lark group custom bot
// webhook. The URL itself carries the bot token, so it is treated as a
// secret and never included in errors or logs.
type FeishuWebhook struct {
	webhookURL string
	secret     string
	client     *http.Client
	now        func() time.Time
}

// NewFeishuWebhook builds a Feishu custom-bot notifier. secret is
// optional; set it when the bot has signature verification enabled.
// client may be nil (a 10s-timeout default is used).
func NewFeishuWebhook(webhookURL, secret string, client *http.Client) *FeishuWebhook {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &FeishuWebhook{
		webhookURL: strings.TrimSpace(webhookURL),
		secret:     strings.TrimSpace(secret),
		client:     client,
		now:        time.Now,
	}
}

type feishuText struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

type feishuHeader struct {
	Template string     `json:"template"`
	Title    feishuText `json:"title"`
}

type feishuCardConfig struct {
	WideScreenMode bool `json:"wide_screen_mode"`
}

type feishuDiv struct {
	Tag  string     `json:"tag"`
	Text feishuText `json:"text"`
}

type feishuButton struct {
	Tag  string     `json:"tag"`
	Text feishuText `json:"text"`
	Type string     `json:"type"`
	URL  string     `json:"url"`
}

type feishuAction struct {
	Tag     string         `json:"tag"`
	Actions []feishuButton `json:"actions"`
}

type feishuHR struct {
	Tag string `json:"tag"`
}

type feishuCard struct {
	Config   feishuCardConfig `json:"config"`
	Header   feishuHeader     `json:"header"`
	Elements []any            `json:"elements"`
}

type feishuPayload struct {
	Timestamp string     `json:"timestamp,omitempty"`
	Sign      string     `json:"sign,omitempty"`
	MsgType   string     `json:"msg_type"`
	Card      feishuCard `json:"card"`
}

type feishuResponse struct {
	Code          *int   `json:"code"`
	Msg           string `json:"msg"`
	StatusCode    *int   `json:"StatusCode"`
	StatusMessage string `json:"StatusMessage"`
}

// Notify implements Notifier by sending an interactive card with the
// title, body and, when n.URL is set, a one-click button to the host.
func (f *FeishuWebhook) Notify(ctx context.Context, n Notification) error {
	if f == nil || f.webhookURL == "" {
		return errors.New("feishu webhook: url is not configured")
	}
	body, err := FeishuMessage(n, f.secret, f.now())
	if err != nil {
		return fmt.Errorf("feishu webhook: encode: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.webhookURL, bytes.NewReader(body))
	if err != nil {
		return errors.New("feishu webhook: invalid webhook url")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := f.client.Do(req)
	if err != nil {
		return errors.New("feishu webhook: request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("feishu webhook: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	code, msg, err := FeishuResult(respBody)
	if err != nil {
		return fmt.Errorf("feishu webhook: decode response: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("feishu webhook: code %d: %s", code, msg)
	}
	return nil
}

// FeishuMessage encodes n for a custom bot, signed when secret is set.
func FeishuMessage(n Notification, secret string, now time.Time) ([]byte, error) {
	return encodeFeishu(buildFeishuCard(n), secret, now)
}

func encodeFeishu(card feishuCard, secret string, now time.Time) ([]byte, error) {
	payload := feishuPayload{MsgType: "interactive", Card: card}
	if secret != "" {
		payload.Timestamp = strconv.FormatInt(now.Unix(), 10)
		payload.Sign = feishuSign(payload.Timestamp, secret)
	}
	return json.Marshal(payload)
}

// FeishuResult reads what a bot answered with HTTP 200: its own code,
// which is 0 when it took the message.
func FeishuResult(answer []byte) (code int, msg string, err error) {
	var result feishuResponse
	if len(bytes.TrimSpace(answer)) > 0 {
		if err := json.Unmarshal(answer, &result); err != nil {
			return 0, "", err
		}
	}
	if result.Code != nil && *result.Code != 0 {
		return *result.Code, result.Msg, nil
	}
	if result.StatusCode != nil {
		return *result.StatusCode, result.StatusMessage, nil
	}
	return 0, "", nil
}

func buildFeishuCard(n Notification) feishuCard {
	title := strings.TrimSpace(n.Title)
	if title == "" {
		title = "Platypus"
	}
	body := strings.TrimSpace(n.Body)
	if body == "" && n.URL == "" {
		body = title
	}
	elements := make([]any, 0, 3)
	tag := "lark_md"
	if n.Plain {
		tag = "plain_text"
	}
	if body != "" {
		elements = append(elements, feishuDiv{
			Tag:  "div",
			Text: feishuText{Tag: tag, Content: body},
		})
	}
	if body != "" && n.URL != "" {
		elements = append(elements, feishuHR{Tag: "hr"})
	}
	if n.URL != "" {
		elements = append(elements, feishuAction{
			Tag: "action",
			Actions: []feishuButton{{
				Tag:  "button",
				Text: feishuText{Tag: "plain_text", Content: cmp.Or(n.LinkText, viewHost.In(translate.Chinese))},
				Type: feishuButtonType(n.Event),
				URL:  n.URL,
			}},
		})
	}
	return feishuCard{
		Config: feishuCardConfig{WideScreenMode: true},
		Header: feishuHeader{
			Template: feishuHeaderTemplate(n.Event),
			Title:    feishuText{Tag: "plain_text", Content: title},
		},
		Elements: elements,
	}
}

func feishuHeaderTemplate(event string) string {
	switch event {
	case EventHostOnline:
		return "green"
	case EventHostOffline:
		return "red"
	default:
		return "blue"
	}
}

func feishuButtonType(event string) string {
	if event == EventHostOffline {
		return "danger"
	}
	return "primary"
}

// feishuSign computes the custom-bot signature from Feishu's signing
// specification: HMAC-SHA256 keyed by "<timestamp>\n<secret>" over an
// empty message, base64-encoded.
func feishuSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
