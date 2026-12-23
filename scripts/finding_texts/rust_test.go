package finding_texts

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const plugins = root + "examples/plugins/system/"

// literal says how a struct of the plugins becomes texts.
type literal struct {
	group string
	// id is the id of the finding, with {} for the struct's own.
	id string
	// key, title, description and remediation are the names of the fields.
	key, title, description, remediation string
}

var literals = map[string]literal{
	"SecurityFinding":   {"finding", "{}", "id", "title", "description", "remediation"},
	"ConfigLeak":        {"finding", "{}", "id", "title", "description", "remediation"},
	"SysctlExpectation": {"finding", "sysctl.{}", "key", "title", "desc", "fix"},
	"BehaviouralRule":   {"finding", "shell.history.behavior.{}", "id", "title", "description", "remediation"},
	// What was found gives the title, the auditor the rest.
	"Rule":    {"finding", "*.{}", "id", "title", "", ""},
	"Check":   {"check", "{}", "id", "title", "description", ""},
	"Auditor": {"check", "{}", "id", "title", "description", ""},
}

// filledIn are the ids, as the code has them, of findings whose texts are all
// taken from one of the other structs, or from a call of finding().
var filledIn = []string{"id", "sysctl.*", "shell.history.behavior.*"}

// rustTexts adds the findings, checks and auditors of the plugins.
func rustTexts(t *testing.T, into texts) {
	const shell = "examples/plugins/shared/shell/src/lib.rs"
	raw, err := os.ReadFile(root + shell)
	if err != nil {
		t.Fatal(err)
	}
	into.add("note", "path.not_shown", map[string]string{"text": source{t, shell, tokens(string(raw))}.constant("NOT_SHOWN")})
	for _, plugin := range []string{"sys-security", "sys-security-windows", "sys-config-audit"} {
		files, err := filepath.Glob(plugins + plugin + "/src/*.rs")
		if err != nil || len(files) == 0 {
			t.Fatalf("no source of %s: %v", plugin, err)
		}
		for _, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(file, "_test.rs") {
				code, _, _ := strings.Cut(string(raw), "\n#[cfg(test)]\nmod ")
				source{t, filepath.Base(file), tokens(code)}.add(into)
			}
		}
	}
}

// rustToken is a comment, a string (raw or not), a character, a name or one
// other character.
var rustToken = regexp.MustCompile(`(?s)//[^\n]*|/\*.*?\*/|r#"(.*?)"#|r"([^"]*)"|"((?:[^"\\]|\\.)*)"|'(?:[^'\\]|\\.[^']*)'|\w+|\S`)

// tok is a string if quoted, else code.
type tok struct {
	text   string
	quoted bool
}

func tokens(code string) []tok {
	var out []tok
	for _, m := range rustToken.FindAllStringSubmatch(code, -1) {
		switch {
		case strings.HasPrefix(m[0], "//"), strings.HasPrefix(m[0], "/*"):
		case strings.HasPrefix(m[0], "r#\""), strings.HasPrefix(m[0], "r\""):
			out = append(out, tok{m[1] + m[2], true})
		case strings.HasPrefix(m[0], "\""):
			out = append(out, tok{unescape(m[3]), true})
		default:
			out = append(out, tok{m[0], false})
		}
	}
	return out
}

var newline = regexp.MustCompile(`\\\n\s*`)

func unescape(s string) string {
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n", `\t`, "\t").Replace(newline.ReplaceAllString(s, ""))
}

type source struct {
	t    *testing.T
	file string
	toks []tok
}

func (s source) add(into texts) {
	for i := 0; i+1 < len(s.toks); i++ {
		before := ""
		if i > 0 {
			before = s.toks[i-1].text
		}
		switch at := s.toks[i].text + s.toks[i+1].text; {
		case s.toks[i].quoted || slices.Contains([]string{"struct", "impl", "fn", ">"}, before):
		case at == "finding(":
			s.call(i+2, into)
		case strings.HasSuffix(at, "{"):
			if lit, ok := literals[s.toks[i].text]; ok {
				s.literal(lit, i+2, into)
			}
		}
	}
}

// parts splits what is in brackets, from i on, at the commas.
func (s source) parts(i int) [][]tok {
	out := [][]tok{nil}
	for depth := 0; i < len(s.toks); i++ {
		tk := s.toks[i]
		if !tk.quoted {
			switch tk.text {
			case "(", "[", "{":
				depth++
			case ")", "]", "}":
				if depth--; depth < 0 {
					return out
				}
			case ",":
				if depth == 0 {
					out = append(out, nil)
					continue
				}
			}
		}
		out[len(out)-1] = append(out[len(out)-1], tk)
	}
	return out
}

var inserted = regexp.MustCompile(`\{\w*\}`)

// textOf is the string in a value, if there is one.
func textOf(value []tok) (string, bool) {
	for i, tk := range value {
		if tk.quoted {
			return tk.text, true
		}
		// A list or a call with a string inside is no text.
		if i > 3 {
			break
		}
	}
	return "", false
}

// literal reads the fields of a struct from i on.
func (s source) literal(lit literal, i int, into texts) {
	fields := map[string][]tok{}
	for _, part := range s.parts(i) {
		if len(part) > 2 && part[1].text == ":" {
			fields[part[0].text] = part[2:]
		}
	}
	id, ok := textOf(fields[lit.key])
	if !ok {
		id = s.constant(fields[lit.key][0].text)
	}
	id = strings.ReplaceAll(lit.id, "{}", inserted.ReplaceAllString(id, "*"))
	found := map[string]string{}
	for field, name := range map[string]string{"title": lit.title, "description": lit.description, "remediation": lit.remediation} {
		if name == "" {
			continue
		}
		if text, ok := textOf(fields[name]); ok {
			found[field] = text
		}
	}
	if len(found) == 0 {
		if !slices.Contains(filledIn, id) {
			s.t.Errorf("%s: no texts found for %s: this test has to learn where they are", s.file, id)
		}
		return
	}
	into.add(lit.group, id, found)
}

// constant is the string of a constant, or its name if there is none.
func (s source) constant(name string) string {
	for i, tk := range s.toks {
		if tk.text == "const" && s.toks[i+1].text == name {
			for _, tk := range s.toks[i:] {
				if tk.quoted {
					return tk.text
				}
			}
		}
	}
	return name
}

// call reads finding(id, title, description, remediation, places).
func (s source) call(i int, into texts) {
	args := s.parts(i)
	var texts []string
	for _, arg := range args {
		if len(arg) == 1 && arg[0].quoted {
			texts = append(texts, arg[0].text)
		}
	}
	if len(texts) != 4 {
		s.t.Errorf("%s: finding() has %d texts instead of 4", s.file, len(texts))
		return
	}
	into.add("finding", texts[0], map[string]string{"title": texts[1], "description": texts[2], "remediation": texts[3]})
}
