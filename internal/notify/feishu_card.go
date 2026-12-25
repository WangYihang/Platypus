package notify

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// FeishuCard is a card with sections in Feishu's markdown (lark_md), or as
// they are when Plain.
type FeishuCard struct {
	Title string
	// Colour of the title, such as red or green.
	Colour   string
	Plain    bool
	Sections []string
	// Buttons open pages; the first is the main one.
	Buttons []FeishuLink
}

// FeishuLink is a button.
type FeishuLink struct{ Text, URL string }

// FeishuEscape keeps a text from being markup, a mention or a link.
var FeishuEscape = strings.NewReplacer(
	"&", "&amp;", "<", "&lt;", ">", "&gt;", "*", "&#42;", "~", "&#126;", "[", "&#91;", "]", "&#93;", "`", "&#96;", "://", "&#58;//",
).Replace

// Encode is the card for a custom bot, signed when secret is set.
func (c FeishuCard) Encode(secret string, now time.Time) ([]byte, error) {
	card := feishuCard{
		Config: feishuCardConfig{WideScreenMode: true},
		Header: feishuHeader{Template: c.Colour, Title: feishuText{Tag: "plain_text", Content: c.Title}},
	}
	tag := "lark_md"
	if c.Plain {
		tag = "plain_text"
	}
	for _, s := range c.Sections {
		card.Elements = append(card.Elements, feishuDiv{Tag: "div", Text: feishuText{Tag: tag, Content: s}})
	}
	buttons := feishuAction{Tag: "action"}
	for i, b := range c.Buttons {
		kind := "default"
		if i == 0 {
			kind = "primary"
		}
		buttons.Actions = append(buttons.Actions, feishuButton{Tag: "button", Text: feishuText{Tag: "plain_text", Content: b.Text}, Type: kind, URL: b.URL})
	}
	if len(buttons.Actions) > 0 {
		card.Elements = append(card.Elements, buttons)
	}
	payload := feishuPayload{MsgType: "interactive", Card: card}
	if secret != "" {
		payload.Timestamp = strconv.FormatInt(now.Unix(), 10)
		payload.Sign = feishuSign(payload.Timestamp, secret)
	}
	return json.Marshal(payload)
}
