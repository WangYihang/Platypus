package accessdoc_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"github.com/WangYihang/Platypus/internal/accessdoc"
)

var perms = []string{"admin:roles", "files:delete", "files:read", "files:write", "hosts:exec", "hosts:read", "projects:read"}

const role = `{
  "version": 1,
  "kind": "role",
  "slug": "deployer",
  "name": "Deployer",
  "is_global": false,
  "is_project": true,
  "permissions": ["files:*", "hosts:read"]
}`

const token = `{
  "$schema": "https://platypus.example.com/api/v1/access/schema.json",
  "version": 1,
  "kind": "token",
  "name": "deploy-web",
  "description": "Puts new files on the hosts",
  "projects": ["web", "shop", "web"],
  "permissions": ["hosts:read", "files:read", "hosts:read"],
  "expires_in_days": 30
}`

func TestParse(t *testing.T) {
	for _, c := range []struct {
		text string
		want accessdoc.Document
	}{
		{role, accessdoc.Document{
			Kind: "role", Slug: "deployer", Name: "Deployer", IsProject: true,
			Permissions: []string{"files:delete", "files:read", "files:write", "hosts:read"},
		}},
		{`{"version":1,"kind":"role","slug":"deployer","name":"Deployer","is_project":true,"host_user":"deploy","permissions":["hosts:exec"]}`, accessdoc.Document{
			Kind: "role", Slug: "deployer", Name: "Deployer", IsProject: true, HostUser: "deploy", Permissions: []string{"hosts:exec"},
		}},
		{token, accessdoc.Document{
			Kind: "token", Name: "deploy-web", Description: "Puts new files on the hosts",
			Projects: []string{"shop", "web"}, Permissions: []string{"files:read", "hosts:read"}, ExpiresInDays: 30,
		}},
		{`{"version":1,"kind":"token","name":"n","projects":"all","permissions":["hosts:read"]}`, accessdoc.Document{
			Kind: "token", Name: "n", AllProjects: true, Permissions: []string{"hosts:read"},
		}},
		{`{"version":1,"kind":"token","name":"n","projects":"all","permissions":["hosts:read"],"addresses":["203.0.113.7","2001:DB8:0::/32","203.0.113.7"]}`, accessdoc.Document{
			Kind: "token", Name: "n", AllProjects: true, Permissions: []string{"hosts:read"}, Addresses: []string{"2001:db8::/32", "203.0.113.7"},
		}},
	} {
		for _, kind := range []string{"", c.want.Kind} {
			p := accessdoc.Parse([]byte(c.text), kind, perms)
			if p.Err() != nil || !reflect.DeepEqual(p.Document, c.want) {
				t.Errorf("%+v, %v; want %+v", p.Document, p.Err(), c.want)
			}
		}
		written, err := json.Marshal(c.want)
		if err != nil {
			t.Fatal(err)
		}
		if again := accessdoc.Parse(written, "", perms); again.Err() != nil || !reflect.DeepEqual(again.Document, c.want) {
			t.Errorf("%s: %+v, %v", written, again.Document, again.Err())
		}
	}
}

// Each mistake is found, in its line.
func TestParseRefuses(t *testing.T) {
	for _, c := range []struct {
		name, text, old, now string
		want                 string // line code value>suggestion
	}{
		{"unknown field", token, `"description"`, `"adresses"`, "6 unknown_field adresses>addresses"},
		{"typing mistake", token, `"projects"`, `"project"`, "0 missing projects|7 unknown_field project>projects"},
		{"other letter case", token, `"projects"`, `"Projects"`, "0 missing projects|7 unknown_field Projects>projects"},
		{"field of a role", token, `"description"`, `"is_global"`, "6 unknown_field is_global"},
		{"field of a token", role, `"is_global": false`, `"projects": "all"`, "6 unknown_field projects"},
		{"later limit", token, `"description"`, `"hosts"`, "6 unknown_field hosts"},
		{"twice", token, `"expires_in_days": 30`, `"projects": "all"`, "9 duplicate_field projects"},
		{"version", token, `"version": 1`, `"version": 2`, "3 wrong_version 1"},
		{"version as text", token, `"version": 1`, `"version": "1"`, "3 wrong_version 1"},
		{"no version", role, `"version": 1,`, ``, "0 missing version"},
		{"kind", token, `"token"`, `"tokens"`, `4 wrong_type "role" or "token"`},
		{"no kind", token, `"kind": "token",`, ``, "0 missing kind"},
		{"no projects", token, `["web", "shop", "web"]`, `[]`, "7 empty projects"},
		{"null", token, `["web", "shop", "web"]`, `null`, "7 wrong_type a list"},
		{"any project", token, `["web", "shop", "web"]`, `"*"`, `7 wrong_type "all" or a list of slugs`},
		{"number in a list", token, `"shop"`, `7`, "7 wrong_type text"},
		{"field of a token in a role", role, `"is_global": false`, `"addresses": ["::1"]`, "6 unknown_field addresses"},
		{"no addresses", token, `"description"`, `"addresses": [ ], "description"`, "6 empty addresses"},
		{"one address as text", token, `"description"`, `"addresses": "::1", "description"`, "6 wrong_type a list"},
		{"no address", token, `"description"`, `"addresses": ["::1", "example.com"], "description"`, "6 bad_address example.com"},
		{"range from its middle", token, `"description"`, `"addresses": ["203.0.113.7/24"], "description"`, "6 bad_address 203.0.113.7/24>203.0.113.0/24"},
		{"no permissions", token, `["hosts:read", "files:read", "hosts:read"]`, `[]`, "8 empty permissions"},
		{"unknown permission", token, `"files:read"`, "\n\"file:read\"", "9 unknown_permission file:read>files:read"},
		{"unlike any", token, `"files:read"`, `"rockets:launch"`, "8 unknown_permission rockets:launch"},
		{"everything", token, `"files:read"`, `"*"`, "8 bad_pattern *"},
		{"half a pattern", token, `"files:read"`, `"files:re*"`, "8 bad_pattern files:re*"},
		{"no such kind", token, `"files:read"`, `"rockets:*"`, "8 bad_pattern rockets:*"},
		{"days", token, `30`, `366`, "9 out_of_range 1 to 365"},
		{"no days", token, `30`, `0`, "9 out_of_range 1 to 365"},
		{"half days", token, `30`, `1.5`, "9 wrong_type a whole number"},
		{"empty name", role, `"Deployer"`, `"  "`, "5 empty name"},
		{"text as bool", role, `false`, `"no"`, "6 wrong_type true or false"},
		{"nowhere", role, `true`, `false`, "0 nowhere "},
		{"control character", role, `"Deployer"`, `"a\u0000"`, "5 bad_text "},
		{"text turned around", role, `"Deployer"`, `"\u202enimda"`, "5 bad_text "},
		{"invisible character", role, `"Deployer"`, `"Admin\u200b"`, "5 bad_text "},
		{"schema", role, `"version": 1`, `"version": 1, "$schema": 5`, "2 wrong_type text"},
		{"comma", role, `1,`, `1`, "3 syntax invalid character '\"' after object key:value pair"},
		{"two documents", role, "]\n}", "]\n}\n{}", "10 syntax invalid character '{' after top-level value"},
		{"cut off", role, "]\n}", "]", "8 syntax unexpected end of JSON input"},
		{"a list", role, role, "[]", "0 syntax it must begin with {"},
		{"nothing", role, role, "", "1 syntax unexpected end of JSON input"},
		{"encoding", role, "Deployer", "\xff", "0 syntax it is not UTF-8"},
		{"too large", role, "Deployer", strings.Repeat("x", accessdoc.MaxBytes), "0 too_large 64 KiB"},
	} {
		if !strings.Contains(c.text, c.old) {
			t.Fatalf("%s: no %s", c.name, c.old)
		}
		p := accessdoc.Parse([]byte(strings.Replace(c.text, c.old, c.now, 1)), "", perms)
		if p.Err() == nil {
			t.Errorf("%s: no error", c.name)
		}
		var got []string
		for _, one := range p.Problems {
			s := fmt.Sprintf("%d %s %s", one.Line, one.Code, one.Value)
			if one.Suggestion != "" {
				s += ">" + one.Suggestion
			}
			if one.Message == "" || strings.Contains(one.Message, "%!") {
				t.Errorf("%s: message %q", c.name, one.Message)
			}
			got = append(got, s)
		}
		if strings.Join(got, "|") != c.want {
			t.Errorf("%s:\n%s, want\n%s", c.name, strings.Join(got, "|"), c.want)
		}
	}
	if p := accessdoc.Parse([]byte(token), "role", perms); len(p.Problems) != 1 || p.Problems[0].Code != accessdoc.CodeWrongKind {
		t.Errorf("a token for a role: %+v", p.Problems)
	}
}

// What the parser takes the schema takes too, and what it names as a
// mistake of the form the schema refuses.
func TestSchema(t *testing.T) {
	raw, err := json.Marshal(accessdoc.Schema(perms))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := jsonschema.CompileString("schema.json", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	valid := func(text string) bool {
		var v any
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			t.Fatal(err)
		}
		return schema.Validate(v) == nil
	}
	for _, text := range []string{role, token} {
		// The schema leaves out nothing but double entries.
		if !valid(text) {
			t.Errorf("refused: %s", text)
		}
		for _, change := range [][2]string{
			{`"name"`, `"nme"`}, {`"version": 1`, `"version": 2`}, {`"hosts:read"`, `"hosts:reed"`}, {`"permissions"`, `"Permissions"`},
		} {
			broken := strings.Replace(text, change[0], change[1], 1)
			if valid(broken) || accessdoc.Parse([]byte(broken), "", perms).Err() == nil {
				t.Errorf("accepted: %s", broken)
			}
		}
	}
}

func TestParseStopsCounting(t *testing.T) {
	text := strings.Replace(token, `"files:read"`, strings.Repeat(`"x:y",`, 5000)+`"files:read"`, 1)
	if n := len(accessdoc.Parse([]byte(text), "", perms).Problems); n != 100 {
		t.Errorf("%d problems", n)
	}
}

func TestIs(t *testing.T) {
	for text, want := range map[string]bool{
		role: true, token: true,
		`{"name":"ci","scopes":["hosts:read"],"ttl_seconds":3600}`: false,
		`{"slug":"x","name":"x","is_project":true}`:                false,
		// Not one to take for the other body, where the limit would be lost.
		`{"Version":1,"name":"ci"}`: true, `{"name":"ci","projects":["web"]}`: true, `{"name":"ci","Projects":["web"]}`: true,
		`{"name":"ci"`: false, `[]`: false, ``: false,
	} {
		if got := accessdoc.Is([]byte(text), accessdoc.KindRole); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
	// A token has scopes in the other body, so permissions are of a document.
	if !accessdoc.Is([]byte(`{"name":"ci","permissions":["hosts:read"]}`), accessdoc.KindToken) {
		t.Error("a token without version and kind is taken for the other body")
	}
}

// Whatever is written: no panic, and a document without problems says the
// same when it is written and read again.
func FuzzParse(f *testing.F) {
	f.Add(role)
	f.Add(token)
	f.Add(`{"kind":"token","kind":"role"}`)
	f.Fuzz(func(t *testing.T, text string) {
		p := accessdoc.Parse([]byte(text), "", perms)
		if p.Err() != nil {
			return
		}
		d := p.Document
		if len(d.Permissions) == 0 && d.Kind == accessdoc.KindToken || !d.AllProjects && len(d.Projects) == 0 && d.Kind == accessdoc.KindToken {
			t.Fatalf("a token that says nothing: %s", text)
		}
		for _, s := range d.Permissions {
			if !slices.Contains(perms, s) || !strings.Contains(text, strings.SplitN(s, ":", 2)[0]) && !strings.Contains(text, `\u`) {
				t.Fatalf("permission %s from %s", s, text)
			}
		}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		again := accessdoc.Parse(raw, d.Kind, perms)
		if again.Err() != nil || !reflect.DeepEqual(again.Document, d) {
			t.Fatalf("%s\nwas read as %+v, written as %s and read as %+v, %v", text, d, raw, again.Document, again.Err())
		}
	})
}

// A user that cannot be one is a problem and not "no user", which is the user of
// the agent. A token has none.
func TestHostUserIsNeverLeftOut(t *testing.T) {
	for _, value := range []string{`""`, `null`, `0`, `"0"`, `"-u"`, `"a b"`, `["deploy"]`} {
		text := `{"version":1,"kind":"role","slug":"d","name":"D","is_project":true,"permissions":["hosts:exec"],"host_user":` + value + `}`
		p := accessdoc.Parse([]byte(text), "role", perms)
		if len(p.Problems) != 1 || p.Problems[0].Path != "/host_user" || p.Problems[0].Code != accessdoc.CodeWrongType {
			t.Errorf("%s: %+v", value, p.Problems)
		}
	}
	p := accessdoc.Parse([]byte(strings.Replace(token, `"name"`, `"host_user": "deploy", "name"`, 1)), "token", perms)
	if len(p.Problems) != 1 || p.Problems[0].Code != accessdoc.CodeUnknownField {
		t.Errorf("a token: %+v", p.Problems)
	}
}
