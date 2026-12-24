package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func goFor(t *testing.T, swagger string) (string, error) {
	t.Helper()
	d, err := parse([]byte(swagger))
	if err != nil {
		t.Fatal(err)
	}
	files, err := golang(d)
	text := string(files["types.gen.go"]) + string(files["operations.gen.go"])
	return regexp.MustCompile(` +`).ReplaceAllString(text, " "), err // gofmt aligns
}

func TestGolang(t *testing.T) {
	got, err := goFor(t, `{
	"definitions": {
		"a.Asked": {"type": "object", "required": ["name"], "properties": {
			"name": {"type": "string"},
			"note": {"type": "string"},
			"tags": {"type": "array", "items": {"type": "string"}},
			"value": {}
		}},
		"a.Row": {"type": "object", "description": "One row.", "required": ["agent_ids", "gone"], "properties": {
			"agent_ids": {"type": "array", "items": {"type": "string"}},
			"state": {"type": "string", "enum": ["up", "down"], "description": "As seen."},
			"gone": {"type": "integer", "x-nullable": true},
			"count": {"type": "integer"},
			"other": {"description": "Another one.", "allOf": [{"$ref": "#/definitions/a.Row"}]},
			"kind": {"$ref": "#/definitions/a.Kind"},
			"raw": {}
		}},
		"a.Kind": {"type": "string", "enum": ["fs.read", "no_space"], "x-enum-descriptions": ["Reads.", ""]},
		"a.Page": {"type": "object", "properties": {"next_cursor": {"type": "string"}, "raw_b64": {"type": "string", "format": "base64"}}}
	},
	"paths": {
		"/p/{pid}/rows/{seq}": {
			"get": {"operationId": "list_rows", "summary": "List rows", "description": "All.",
				"parameters": [
					{"name": "pid", "in": "path", "required": true, "type": "string"},
					{"name": "seq", "in": "path", "required": true, "type": "integer"},
					{"name": "from", "in": "query", "required": true, "type": "string", "description": "Where"},
					{"name": "live", "in": "query", "type": "boolean"},
					{"name": "tag", "in": "query", "type": "array", "items": {"type": "string"}, "collectionFormat": "multi"}
				],
				"responses": {"200": {"description": "OK", "schema": {"$ref": "#/definitions/a.Page"}}, "404": {"schema": {"$ref": "#/definitions/a.Row"}}}},
			"put": {"operationId": "put_row",
				"parameters": [
					{"name": "body", "in": "body", "required": true, "schema": {"$ref": "#/definitions/a.Asked"}},
					{"name": "Content-Digest", "in": "header", "type": "string"},
					{"name": "Range", "in": "header", "type": "string"}
				],
				"responses": {"204": {"description": "No Content"}}}
		},
		"/file": {
			"get": {"operationId": "get_file", "responses": {"200": {"schema": {"type": "file"}}}},
			"post": {"operationId": "send_file", "parameters": [{"name": "body", "in": "body", "schema": {"type": "string"}}],
				"responses": {"200": {"schema": {"type": "object", "properties": {"n": {"type": "integer"}}}}}}
		},
		"/page": {"get": {"operationId": "page_figures", "x-web-ui": true, "responses": {}}},
		"/ws": {"get": {"operationId": "open_terminal", "responses": {}}},
		"/run": {"post": {"operationId": "run", "responses": {
			"200": {"description": "OK", "schema": {"$ref": "#/definitions/a.Row"}},
			"202": {"description": "Later", "schema": {"$ref": "#/definitions/a.Page"}}}}}
	}}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// What is sent: nil leaves it out, and empty is sent.
		"\tName string `json:\"name\"`\n",
		"\tNote *string `json:\"note,omitzero\"`\n",
		"\tTags []string `json:\"tags,omitzero\"`\n",
		"\tValue any `json:\"value,omitzero\"`\n",
		// What comes back.
		"// One row.\ntype Row struct {\n\tAgentIDs []string `json:\"agent_ids\"`\n",
		"\t// As seen.\n\t// One of: up, down\n\tState string `json:\"state,omitzero\"`\n",
		"\tGone *int64 `json:\"gone\"`\n",
		"\tCount int64 `json:\"count,omitzero\"`\n",
		"\tRawB64 []byte `json:\"raw_b64,omitzero\"`\n",
		"\t// Another one.\n\tOther *Row `json:\"other,omitzero\"`\n",
		"\tKind Kind `json:\"kind,omitzero\"`\n",
		"\tRaw json.RawMessage `json:\"raw,omitzero\"`\n",
		"\tKindFSRead Kind = \"fs.read\" // Reads.\n\tKindNoSpace Kind = \"no_space\"\n",
		"func (p *Page) nextCursor() string { return p.NextCursor }\n",
		// Operations.
		"type ListRowsQuery struct {\n\tLive *bool `url:\"live\"`\n\tTag []string `url:\"tag\"`\n}\n",
		"// ListRows: List rows\n// All.\n// from: Where\nfunc (c *Client) ListRows(ctx context.Context, pid string, seq int64, from string, q *ListRowsQuery) (*Page, error) {\n" +
			"\treturn call[Page](ctx, c, request{method: \"GET\", path: \"/p/\" + url.PathEscape(pid) + \"/rows/\" + strconv.FormatInt(seq, 10), query: query(q, \"from\", from)})\n}\n",
		"type PutRowQuery struct {\n\tContentDigest string `header:\"Content-Digest\"`\n\tRange string `header:\"Range\"`\n}\n",
		"PutRow(ctx context.Context, q *PutRowQuery, body *Asked) error {\n\treturn c.none(",
		"query: query(q), header: header(q), body: body})",
		"GetFile(ctx context.Context) (*http.Response, error) {\n\treturn c.send(",
		"SendFile(ctx context.Context, body io.Reader) (*SendFileAnswer, error)",
		"type RunAnswer struct {\n\t// Later\n\tPage *Page\n\tRow *Row\n}\n",
		"\t\tcase 202:\n\t\t\treturn &answer.Page\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in:\n%s", want, got)
		}
	}
	for _, out := range []string{"PageFigures", "OpenTerminal"} {
		if strings.Contains(got, out) {
			t.Errorf("%s is not left out", out)
		}
	}
}

func TestGolangRefuses(t *testing.T) {
	const get = `{"definitions": {"a.X": {}}, "paths": {"/a": {"get": {"operationId": "a", "responses": {}, "parameters": [%s]}}}}`
	for name, spec := range map[string]string{
		"two fields with one name":   `{"definitions": {"a.X": {"type": "object", "properties": {"a_b": {"type": "string"}, "a.b": {"type": "string"}}}}}`,
		"two types with one name":    `{"definitions": {"a.AAnswer": {}}, "paths": {"/a": {"get": {"operationId": "a", "responses": {"200": {"schema": {"type": "object"}}}}}}}`,
		"a type it does not know":    `{"definitions": {"a.X": {"type": "date"}}}`,
		"fields and other values":    `{"definitions": {"a.X": {"type": "object", "properties": {"a": {}}, "additionalProperties": true}}}`,
		"a list with commas":         fmt.Sprintf(get, `{"name": "l", "in": "query", "type": "array", "items": {"type": "string"}, "collectionFormat": "csv"}`),
		"a form":                     fmt.Sprintf(get, `{"name": "f", "in": "formData", "type": "string"}`),
		"two operations of one name": `{"paths": {"/a": {"get": {"operationId": "a_b", "responses": {}}, "put": {"operationId": "a.b", "responses": {}}}}}`,
	} {
		if _, err := goFor(t, spec); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestGoNames(t *testing.T) {
	for in, want := range map[string]string{"agent_ids": "AgentIDs", "fs_read": "FSRead", "os": "OS", "cwd": "Cwd", "url": "URL", "public_ipv4": "PublicIPv4"} {
		if got := goName(in); got != want {
			t.Errorf("goName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"agent_id": "agentID", "id": "id", "Content-Digest": "contentDigest", "type": "type_", "q": "q_"} {
		if got := argName(in); got != want {
			t.Errorf("argName(%q) = %q, want %q", in, got, want)
		}
	}
}
