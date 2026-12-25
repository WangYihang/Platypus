package finding_texts

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// webUICopy has the Chinese of the web UI that the server needs for host
// reports and alert messages: Go cannot embed files of another module.
const webUICopy = "internal/translate/web-ui.zh-CN.json"

// copies are files of the web UI that the server needs as they are.
var copies = map[string]string{
	"desktop/frontend/src/i18n/locales/zh-CN/details.json": "internal/translate/details.zh-CN.json",
	"desktop/frontend/src/lib/osNames.json":                "internal/notify/os_names.json",
}

func TestServerHasTheFilesOfTheWebUI(t *testing.T) {
	for from, to := range copies {
		want, err := os.ReadFile(root + from)
		if err != nil {
			t.Fatal(err)
		}
		if *update {
			if err := os.WriteFile(root+to, want, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := os.ReadFile(root + to); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is not up to date (%v); run: go test ./scripts/finding_texts -update", to, err)
		}
	}
}

// reportWords are groups of words of the web UI by their names in the server.
// Those with value_ are for the values of sentences.
var reportWords = map[string][]string{
	"section":           {"host", "report", "sections"},
	"severity":          {"common", "severity"},
	"alert_state":       {"alerts", "state"},
	"login":             {"collected", "logins", "kinds"},
	"container_flag":    {"collected", "containers", "flags"},
	"container_state":   {"collected", "containers", "states"},
	"autostart_kind":    {"system", "autostart", "kinds"},
	"autostart_trigger": {"system", "autostart", "triggers"},
	"autostart_flag":    {"system", "autostart", "flags"},
	"alert_kind":        {"alerts", "kind"},
	"task_kind":         {"tasks", "kind"},
	"task_outcome":      {"tasks", "outcome"},
	"value_severity":    {"common", "severity"},
	"value_item":        {"alerts", "item"},
	"value_kind":        {"inventory", "kind"},
}

func TestReportsHaveTheTextsOfTheWebUI(t *testing.T) {
	want := struct {
		Words    map[string]any `json:"words"`
		Findings texts          `json:"findings"`
	}{map[string]any{}, read(t, chinese)}
	for name, path := range reportWords {
		raw, err := os.ReadFile(root + "desktop/frontend/src/i18n/locales/zh-CN/" + path[0] + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var group any
		if err := json.Unmarshal(raw, &group); err != nil {
			t.Fatal(err)
		}
		for _, key := range path[1:] {
			group = group.(map[string]any)[key]
		}
		if group == nil {
			t.Fatalf("the web UI has no words %v", path)
		}
		want.Words[name] = group
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	if err := e.Encode(want); err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(root+webUICopy, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(root + webUICopy); err != nil || !bytes.Equal(got, b.Bytes()) {
		t.Errorf("%s is not up to date (%v); run: go test ./scripts/finding_texts -update", webUICopy, err)
	}
}
