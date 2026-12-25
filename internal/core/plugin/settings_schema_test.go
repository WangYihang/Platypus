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

// The validator quotes a value escaped, so nothing that it says about a secret
// is shown, nor about a part of one.
func TestCheckSettings_NothingAboutASecret(t *testing.T) {
	const secret = `hid"den'\` + "\n"
	inside, err := json.Marshal(map[string]string{"mail": secret})
	if err != nil {
		t.Fatal(err)
	}
	const email = `{"type":"string","format":"email"}`
	const content = `{"contentMediaType":"application/json","contentSchema":{"properties":{"mail":` + email + `}}}`
	draft7 := func(properties string) string {
		return `{"$schema":"http://json-schema.org/draft-07/schema#","properties":` + properties + `}`
	}
	for _, tc := range []struct {
		name, schema, field string
		settings            map[string]any
	}{
		{"itself", draft7(`{"a":` + email + `}`), "/a", map[string]any{"a": secret}},
		{"one of several", draft7(`{"a":{"allOf":[{"anyOf":[` + email + `]}]}}`), "/a", map[string]any{"a": secret}},
		{"a part of it", draft7(`{"a":` + content + `}`), "/a", map[string]any{"a": string(inside)}},
		{"in a list", draft7(`{"a":{"items":` + email + `}}`), "/a/0", map[string]any{"a": []any{secret}}},
		{"a name with a slash", draft7(`{"a/b ~":` + email + `}`), "/a~1b ~0", map[string]any{"a/b ~": secret}},
		{"a tilde that is not escaped", draft7(`{"a~b":` + email + `}`), "/a~b", map[string]any{"a~b": secret}},
	} {
		err := CheckSettings([]byte(tc.schema), tc.settings, []string{tc.field})
		if want := tc.field + ": the value of the secret does not fit the plugin's schema"; err == nil || err.Error() != want {
			t.Errorf("%s: %v; want %q", tc.name, err, want)
		}
	}
}
