package main

import (
	"strings"
	"testing"
)

func TestGenerate(t *testing.T) {
	got, err := generate([]byte(`{"definitions": {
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

func TestGenerateRefuses(t *testing.T) {
	for name, spec := range map[string]string{
		"a keyword it does not know": `{"definitions": {"a.B": {"type": "object", "oneOf": []}}}`,
		"two types with one name":    `{"definitions": {"a.ListItem": {}, "a.List-a_Item": {}, "a.Item": {}}}`,
	} {
		if _, err := generate([]byte(spec)); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
