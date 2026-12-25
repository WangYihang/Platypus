// Package notify sends messages to services outside: webhooks with their
// addresses checked, through proxies, mail servers, and Feishu cards.
package notify

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
)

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

// feishuSign computes the custom-bot signature from Feishu's signing
// specification: HMAC-SHA256 keyed by "<timestamp>\n<secret>" over an
// empty message, base64-encoded.
func feishuSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
