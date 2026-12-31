package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-openapi/spec"

	"github.com/WangYihang/Platypus/internal/server/access"
)

const description = `{
	"tags": [{"name": "hosts"}],
	"definitions": {
		"tag": {"required": ["key", "kind", "host_ids"], "properties": {
			"key": {"type": "string", "example": "env"},
			"kind": {"allOf": [{"$ref": "#/definitions/kind"}]},
			"host_ids": {"type": "array", "items": {"type": "string"}},
			"value": {"type": "string", "example": "prod"},
			"note": {"type": "string"}
		}},
		"kind": {"type": "string", "enum": ["own", "found"]},
		"text": {"required": ["text"], "properties": {"text": {"type": "string"}}}
	},
	"paths": {"/hosts/{hid}": {
		"post": {"operationId": "tag_host", "tags": ["hosts"], "security": [{"BearerAuth": []}], "parameters": [
			{"name": "hid", "in": "path", "required": true, "type": "string"},
			{"name": "limit", "in": "query", "type": "integer"},
			{"name": "body", "in": "body", "required": true, "schema": {"$ref": "#/definitions/tag"}}
		]},
		"put": {"operationId": "wrong", "tags": ["other"], "parameters": [
			{"name": "path", "in": "query", "required": true, "type": "string"},
			{"name": "body", "in": "body", "required": true, "schema": {"$ref": "#/definitions/text"}}
		]},
		"get": {"operationId": "page_figures", "tags": ["hosts"], "x-web-ui": true, "parameters": [
			{"name": "address", "in": "query", "type": "string", "example": "a"}
		]}
	}}
}`

func TestComplete(t *testing.T) {
	var api spec.Swagger
	if err := json.Unmarshal([]byte(description), &api); err != nil {
		t.Fatal(err)
	}
	err := complete(&api, map[string]access.Need{
		"POST /hosts/:hid": {Permissions: []string{"hosts:annotate"}, Session: true},
		"PUT /hosts/:hid":  {},
		"GET /hosts/:hid":  {Nobody: true},
	})
	for _, want := range []string{"rules.go differ", `the group "other"`, "the parameter path", `no example:"…" for body.text`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in: %v", want, err)
		}
	}
	if err != nil && strings.Contains(err.Error(), "tag_host") {
		t.Errorf("nothing is wrong with tag_host: %v", err)
	}
	if e := api.Paths.Paths["/hosts/{hid}"].Get.Parameters[0].Example; e != nil {
		t.Errorf("page_figures has the example %v where Swagger 2.0 allows none", e)
	}
	op := api.Paths.Paths["/hosts/{hid}"].Post
	got, err := json.Marshal([]any{op.Extensions, op.Parameters[0].Extensions, op.Parameters[1].Example})
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"x-example":{"host_ids":["3f2b8c1d-5a64-4e0f-9b7a-2d1c6e8f4a53"],"key":"env","kind":"own","value":"prod"},"x-permissions":["hosts:annotate"],"x-session-only":true},{"x-example":"3f2b8c1d-5a64-4e0f-9b7a-2d1c6e8f4a53"},null]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
