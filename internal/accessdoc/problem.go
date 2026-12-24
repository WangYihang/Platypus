package accessdoc

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Codes of the problems and warnings of a document.
const (
	CodeSyntax            = "syntax"             // no JSON object
	CodeTooLarge          = "too_large"          // value: the limit
	CodeUnknownField      = "unknown_field"      // value: its name
	CodeDuplicateField    = "duplicate_field"    // value: its name
	CodeMissing           = "missing"            // value: the name of the field
	CodeWrongType         = "wrong_type"         // value: what belongs there
	CodeWrongVersion      = "wrong_version"      // value: the version this server reads
	CodeWrongKind         = "wrong_kind"         // value: the kind that belongs here
	CodeBadText           = "bad_text"           // control or invisible characters
	CodeBadSlug           = "bad_slug"           // other characters than a new slug can have
	CodeEmpty             = "empty"              // value: the name of the field
	CodeOutOfRange        = "out_of_range"       // value: the range
	CodeNowhere           = "nowhere"            // a role neither for the server nor for projects
	CodeUnknownPermission = "unknown_permission" // value: its name
	CodeBadPattern        = "bad_pattern"        // value: the pattern
	CodeNotHeld           = "not_held"           // value: the permission
	CodeServerPermission  = "server_permission"  // value: the permission
	CodeUnknownProject    = "unknown_project"    // value: its slug
	CodeBadAddress        = "bad_address"        // value: what is there
	CodeOnlyNew           = "only_new"           // value: the name of the field
	CodeOtherSlug         = "other_slug"         // value: the slug that belongs here
	CodeRefused           = "refused"            // value: why saving would be refused

	// Warnings.
	CodeScopesBind    = "scopes_bind"     // the scopes of an old token begin to count everywhere
	CodeNotThere      = "not_there"       // value: permissions the caller lacks in this one project
	CodeOwnAdminRoles = "own_admin_roles" // the caller's own role loses admin:roles
)

var texts = map[string]string{
	CodeSyntax:            "this is not a JSON object: %s",
	CodeTooLarge:          "too large: the limit is %s",
	CodeUnknownField:      "there is no field %q",
	CodeDuplicateField:    "%q is there twice",
	CodeMissing:           "%q is missing",
	CodeWrongType:         "this must be %s",
	CodeWrongVersion:      "this server reads version %s",
	CodeWrongKind:         "this must be a %s",
	CodeBadText:           "control and invisible characters are not allowed here",
	CodeBadSlug:           "a slug has lowercase letters, digits and hyphens only",
	CodeEmpty:             "%q must not be empty",
	CodeOutOfRange:        "this must be %s",
	CodeNowhere:           "the role must be for the server or for projects",
	CodeUnknownPermission: "there is no permission %q",
	CodeBadPattern:        "%q is no pattern: write a permission, or all of one kind, such as files:*",
	CodeNotHeld:           "you do not have %s there, so you cannot give it",
	CodeServerPermission:  "%s is a permission for the whole server: a token for chosen projects cannot have it",
	CodeUnknownProject:    "there is no project %q, or you are not in it",
	CodeBadAddress:        "%q is no address and no range, such as 203.0.113.0/24",
	CodeOnlyNew:           "%q is only for a new token",
	CodeOtherSlug:         "this role is %q: a role keeps its slug",
	CodeRefused:           "%s",
	CodeScopesBind:        "this older token may do more than its permissions say: from now on they count everywhere",
	CodeNotThere:          "in this project the token can do less, as you do not have %s there",
	CodeOwnAdminRoles:     "your own role would no longer manage roles",
}

// DocProblem is one thing that is wrong in a document, or a warning.
type DocProblem struct {
	// Path is where, as a JSON pointer: /permissions/3.
	Path string `json:"path"`
	// Line is the line in the text, from 1; 0 if it has none.
	Line int `json:"line,omitempty"`
	// Code says what, for programs; Value is what it is about.
	Code  string `json:"code"`
	Value string `json:"value,omitempty"`
	// Suggestion is what was probably meant.
	Suggestion string `json:"suggestion,omitempty"`
	// Message says it in English.
	Message string `json:"message"`
}

// NewProblem is the problem code at path.
func NewProblem(path, code, value string) DocProblem {
	text := texts[code]
	if strings.Contains(text, "%") {
		text = fmt.Sprintf(text, value)
	}
	return DocProblem{Path: path, Code: code, Value: value, Message: text}
}

// Problems are the error of a document that cannot be saved.
type Problems struct{ List []DocProblem }

func (p *Problems) Error() string {
	msgs := make([]string, 0, 3)
	for i, one := range p.List {
		if i == 3 {
			msgs = append(msgs, fmt.Sprintf("and %d more", len(p.List)-i))
			break
		}
		where := one.Path
		if one.Line > 0 {
			where = fmt.Sprintf("line %d", one.Line)
		}
		msgs = append(msgs, strings.TrimPrefix(where+": "+one.Message, ": "))
	}
	return strings.Join(msgs, "; ")
}

// closest is the one of names that was probably meant by name, or "".
func closest(name string, names []string) string {
	best, bestAt := "", 3
	for _, n := range names {
		if strings.EqualFold(n, name) {
			return n
		}
		if d := distance(name, n); d < bestAt && d < len(n)/2 {
			best, bestAt = n, d
		}
	}
	return best
}

// distance is how many letters must be put in, taken out or replaced to make
// a from b. Long names are far apart.
func distance(a, b string) int {
	if len(a) > 64 || len(b) > 64 {
		return 64
	}
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		prev := row[0]
		row[0] = i + 1
		for j := range len(b) {
			change := prev
			if a[i] != b[j] {
				change++
			}
			prev = row[j+1]
			row[j+1] = min(change, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

// sortProblems puts them in the order of the text.
func sortProblems(list []DocProblem) {
	slices.SortStableFunc(list, func(a, b DocProblem) int { return cmp.Compare(a.Line, b.Line) })
}
