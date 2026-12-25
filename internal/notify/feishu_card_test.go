package notify

import (
	"strings"
	"testing"
	"time"
)

func TestFeishuCard(t *testing.T) {
	card := FeishuCard{Title: "web-01", Colour: "red", Sections: []string{"offline"}}
	encode := func(secret string) string {
		body, err := card.Encode(secret, time.Unix(1700000000, 0))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	const markup = `{"msg_type":"interactive","card":{"config":{"wide_screen_mode":true},"header":{"template":"red","title":{"tag":"plain_text","content":"web-01"}},` +
		`"elements":[{"tag":"div","text":{"tag":"lark_md","content":"offline"}}]}}`
	if got := encode(""); got != markup {
		t.Errorf("card %s", got)
	}
	card.Plain, card.Buttons = true, []FeishuLink{{"Open", "https://a.example"}, {"Mute", "https://b.example"}}
	// The signature is that of Feishu's algorithm, made with openssl.
	for _, want := range []string{`{"timestamp":"1700000000","sign":"IQzyjQobcV1qS+/BeThXbxWBKBbtm0Y7qppXNbvReFI="`, `{"tag":"plain_text","content":"offline"}`, `"type":"primary","url":"https://a.example"`, `"type":"default","url":"https://b.example"`} {
		if got := encode("sign-secret"); !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}
