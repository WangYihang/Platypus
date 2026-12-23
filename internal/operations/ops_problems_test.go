package operations

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/WangYihang/Platypus/internal/hardware"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostbackups"
	"github.com/WangYihang/Platypus/internal/hostservices"
)

// The web UI has the texts of the problems itself, to have them in every
// language. In English they are those that the API and MCP answer with.
func TestProblemTextsOfTheUI(t *testing.T) {
	read := func(lang string) (texts struct{ Title, Meaning, Remedy map[string]string }) {
		t.Helper()
		raw, err := os.ReadFile("../../desktop/frontend/src/i18n/locales/" + lang + "/problems.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &texts); err != nil {
			t.Fatal(err)
		}
		return texts
	}
	en, zh := read("en-US"), read("zh-CN")
	rules := map[string]hostaudit.Rule{}
	for _, id := range hardware.Flags() {
		rules[id] = hardware.Rule(id)
	}
	for _, id := range hostservices.Flags() {
		rules[id] = hostservices.Rule(id)
	}
	for _, id := range []string{"backup_missing", "backup_old", "backup_empty", "backup_small"} {
		rules[id] = hostbackups.Rule(id)
	}
	for id, r := range rules {
		if en.Title[id] != r.Title || en.Meaning[id] != r.Description || en.Remedy[id] != r.Remediation {
			t.Errorf("%s: problems.json says something else than the rule", id)
		}
		if zh.Title[id] == "" || zh.Meaning[id] == "" || zh.Remedy[id] == "" {
			t.Errorf("%s has no Chinese texts", id)
		}
	}
}
