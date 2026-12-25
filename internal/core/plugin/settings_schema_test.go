package plugin

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCheckSettings(t *testing.T) {
	const schema = `{"type":"object","required":["url"],"additionalProperties":false,"properties":{
		"url":{"type":"string"},"port":{"type":"integer"},"mode":{"enum":["a","b"]},"list":{"type":"array","items":{"type":"integer"}},
		"password":{"type":"string","pattern":"^x"}}}`
	many := `{"url":"u","list":[` + strings.TrimSuffix(strings.Repeat("1,", maxSettingsList+1), ",") + `]}`
	for _, tc := range []struct{ name, schema, settings, want string }{
		{"fits", schema, `{"url":"u","port":25,"password":"xyz"}`, ""},
		{"a wrong type", schema, `{"url":"u","port":"x"}`, "/port: expected integer, but got string"},
		{"in a list", schema, `{"url":"u","list":[1,"x"]}`, "/list/1: expected integer, but got string"},
		{"a missing one", schema, `{}`, "missing properties: 'url'"},
		{"a secret", schema, `{"url":"u","password":"hidden"}`, "/password: the value of the secret does not fit the plugin's schema"},
		{"a secret quoted for the whole", `{"const":{"password":"other-hidden"}}`, `{"password":"hidden"}`, "const failed"},
		{"a long list", schema, many, "a list in the settings has more than 1000 entries"},
		{"too long", schema, `{"url":"` + strings.Repeat("u", maxSettingsBytes) + `"}`, "at most 16384 are possible"},
		{"a file", `{"$ref":"file:///etc/passwd"}`, `{}`, "($ref)"},
		{"itself", `{"properties":{"a":{"$ref":"#"}}}`, `{}`, "($ref)"},
		{"another dialect", `{"$schema":"https://example.com/schema"}`, `{}`, "https://example.com/schema"},
		{"no schema", `7`, `{}`, "the plugin's schema"},
	} {
		var settings map[string]any
		if err := json.Unmarshal([]byte(tc.settings), &settings); err != nil {
			t.Fatal(err)
		}
		err := CheckSettings([]byte(tc.schema), settings, []string{"/password"})
		switch {
		case (err == nil) != (tc.want == ""), err != nil && !strings.Contains(err.Error(), tc.want):
			t.Errorf("%s: %v; want %q", tc.name, err, tc.want)
		case err != nil && strings.Contains(err.Error(), "hidden"):
			t.Errorf("%s: the error quotes the secret: %v", tc.name, err)
		}
	}
}
