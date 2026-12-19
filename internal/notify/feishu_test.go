package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFeishuWebhook_NotifyWithSignature(t *testing.T) {
	type captured struct {
		path        string
		contentType string
		body        map[string]any
	}
	got := make(chan captured, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		_ = json.Unmarshal(body, &parsed)
		got <- captured{path: r.URL.Path, contentType: r.Header.Get("Content-Type"), body: parsed}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	defer srv.Close()

	fixed := time.Unix(1700000000, 0).UTC()
	f := NewFeishuWebhook(srv.URL+"/hook", "sign-secret", srv.Client())
	f.now = func() time.Time { return fixed }
	const hostURL = "https://platypus.example.com/projects/default/hosts/h1/files"
	if err := f.Notify(context.Background(), Notification{
		Event: EventHostOnline,
		Title: "[Platypus] 主机上线",
		Body:  "**主机**: web-01",
		URL:   hostURL,
		At:    fixed,
	}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	c := <-got
	if c.path != "/hook" || !strings.HasPrefix(c.contentType, "application/json") {
		t.Fatalf("request = %+v", c)
	}
	if c.body["msg_type"] != "interactive" {
		t.Errorf("msg_type = %v; want interactive", c.body["msg_type"])
	}
	card, _ := c.body["card"].(map[string]any)
	header, _ := card["header"].(map[string]any)
	if header["template"] != "green" {
		t.Errorf("header.template = %v; want green", header["template"])
	}
	title, _ := header["title"].(map[string]any)
	if title["content"] != "[Platypus] 主机上线" {
		t.Errorf("header.title.content = %q", title["content"])
	}
	elements, _ := card["elements"].([]any)
	if len(elements) != 3 {
		t.Fatalf("card elements = %#v; want body + hr + action", elements)
	}
	div, _ := elements[0].(map[string]any)
	divText, _ := div["text"].(map[string]any)
	if divText["tag"] != "lark_md" || divText["content"] != "**主机**: web-01" {
		t.Errorf("body text = %#v", divText)
	}
	div, _ = elements[1].(map[string]any)
	if div["tag"] != "hr" {
		t.Errorf("divider = %#v", div)
	}
	action, _ := elements[2].(map[string]any)
	actions, _ := action["actions"].([]any)
	button, _ := actions[0].(map[string]any)
	if button["url"] != hostURL || button["type"] != "primary" {
		t.Errorf("button = %#v", button)
	}
	buttonText, _ := button["text"].(map[string]any)
	if buttonText["content"] != "查看主机" {
		t.Errorf("button text = %q", buttonText["content"])
	}
	ts := "1700000000"
	if c.body["timestamp"] != ts {
		t.Errorf("timestamp = %v; want %s", c.body["timestamp"], ts)
	}
	if c.body["sign"] != feishuSign(ts, "sign-secret") {
		t.Errorf("sign = %v; want %s", c.body["sign"], feishuSign(ts, "sign-secret"))
	}
}

func TestFeishuWebhook_Errors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":19001,"msg":"invalid sign"}`))
	}))
	defer srv.Close()
	f := NewFeishuWebhook(srv.URL, "", srv.Client())
	err := f.Notify(context.Background(), Notification{Title: "test"})
	if err == nil || !strings.Contains(err.Error(), "19001") || !strings.Contains(err.Error(), "invalid sign") {
		t.Fatalf("Notify error = %v; want Feishu code/message", err)
	}
	if strings.Contains(err.Error(), srv.URL) {
		t.Errorf("error leaked webhook URL: %v", err)
	}
}
