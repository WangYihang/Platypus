package main

import (
	"strings"
	"testing"
)

func TestTypescript(t *testing.T) {
	d, err := parse([]byte(`{"definitions": {
		"internal_api.hostRow": {"type": "object", "description": "One host.", "required": ["id", "tags"], "properties": {
			"id": {"type": "string"},
			"tags": {"type": "array", "x-nullable": true, "items": {"$ref": "#/definitions/storage.Item"}},
			"state": {"type": "string", "enum": ["up", "down"], "description": "As seen\nlast."},
			"kinds": {"type": "array", "items": {"type": "string", "enum": ["a", "b"]}},
			"counts": {"type": "object", "additionalProperties": {"type": "integer"}},
			"raw": {}
		}},
		"storage.Item": {"type": "object", "properties": {"n": {"type": "integer"}}},
		"alerts.Item": {"type": "string", "enum": ["x"]},
		"ops.List-storage_Item": {"type": "object"}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	got := typescript(d, false)
	for _, want := range []string{
		"/** One host. */\nexport interface HostRow {\n",
		"    id: string;\n",
		"    tags: StorageItem[] | null;\n",
		"    /**\n     * As seen\n     * last.\n     */\n    state?: \"up\" | \"down\";\n",
		"    kinds?: (\"a\" | \"b\")[];\n",
		"    counts?: Record<string, number>;\n",
		"    raw?: unknown;\n",
		"export type AlertsItem = \"x\";\n",
		"export type ListStorageItem = Record<string, unknown>;\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in:\n%s", want, got)
		}
	}
}

func TestTypescriptOperations(t *testing.T) {
	d, err := parse([]byte(`{
	"definitions": {
		"a.Row": {"type": "object", "properties": {"state": {"type": "string", "enum": ["up"]}}},
		"a.Page": {"type": "object"}
	},
	"paths": {
		"/p/{agent_id}/rows": {
			"get": {"operationId": "list_rows", "summary": "List rows", "description": "All.",
				"parameters": [
					{"name": "agent_id", "in": "path", "required": true, "type": "string"},
					{"name": "package", "in": "query", "required": true, "type": "string", "description": "Where"},
					{"name": "tag", "in": "query", "type": "array", "items": {"type": "string"}, "collectionFormat": "multi", "description": "Of the host"},
					{"name": "X-Id", "in": "header", "type": "string"}
				],
				"responses": {"200": {"schema": {"$ref": "#/definitions/a.Page"}}, "404": {"schema": {"$ref": "#/definitions/a.Row"}}}},
			"put": {"operationId": "put_row",
				"parameters": [{"name": "agent_id", "in": "path", "required": true, "type": "string"}, {"name": "body", "in": "body", "schema": {"$ref": "#/definitions/a.Row"}}],
				"responses": {"204": {"description": "No Content"}}}
		},
		"/file": {
			"get": {"operationId": "get_file", "responses": {"200": {"schema": {"type": "file"}}}},
			"post": {"operationId": "send_file", "parameters": [{"name": "body", "in": "body", "required": true, "schema": {"type": "string"}}],
				"responses": {"200": {"schema": {"type": "object", "required": ["n"], "properties": {"n": {"type": "integer"}, "m": {"$ref": "#/definitions/a.Row"}}}}}}
		},
		"/page": {"get": {"operationId": "page_figures", "x-web-ui": true, "responses": {}}},
		"/ws": {"get": {"operationId": "open_terminal", "responses": {}}},
		"/run": {"post": {"operationId": "run", "responses": {
			"200": {"schema": {"$ref": "#/definitions/a.Row"}}, "202": {"schema": {"$ref": "#/definitions/a.Page"}}}}}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := typescriptOperations(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    /**\n     * List rows\n     * All.\n     * @param package_ Where\n     */\n    listRows(agentId: string, package_: string, query?: ListRowsQuery): Promise<t.Page> {\n" +
			"        return this.#http.json(\"GET\", `/p/${encodeURIComponent(agentId)}/rows`, { query: { package: package_, ...query }, headers: [\"X-Id\"] });\n",
		"export interface ListRowsQuery {\n    /** Of the host */\n    tag?: string[];\n    \"X-Id\"?: string;\n}\n",
		"putRow(agentId: string, body?: t.Row): Promise<void> {\n        return this.#http.none(",
		"getFile(): Promise<Answer> {\n        return this.#http.send(\"GET\", `/file`);\n",
		"sendFile(body: Uint8Array): Promise<{ m?: t.Row; n: number }> {\n",
		"run(): Promise<t.Row | t.Page>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in:\n%s", want, got)
		}
	}
	for _, out := range []string{"pageFigures", "openTerminal"} {
		if strings.Contains(got, out) {
			t.Errorf("%s is not left out", out)
		}
	}
	if types := typescript(d, true); !strings.Contains(types, "state?: \"up\" | (string & {});") {
		t.Errorf("a newer server may have other values:\n%s", types)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, spec := range map[string]string{
		"a keyword it does not know": `{"definitions": {"a.B": {"type": "object", "oneOf": []}}}`,
		"two types with one name":    `{"definitions": {"a.ListItem": {}, "a.List-a_Item": {}, "a.Item": {}}}`,
		"an unknown word of a route": `{"paths": {"/a": {"get": {"operationId": "a", "deprecated": true}}}}`,
	} {
		if _, err := parse([]byte(spec)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
