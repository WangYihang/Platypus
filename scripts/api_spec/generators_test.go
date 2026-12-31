package main

import (
	"encoding/json"
	"testing"

	"github.com/go-openapi/spec"
)

func TestForGenerators(t *testing.T) {
	adapted := func(definitions string) (string, error) {
		var api spec.Swagger
		if err := json.Unmarshal([]byte(`{"definitions": `+definitions+`}`), &api); err != nil {
			t.Fatal(err)
		}
		err := forGenerators(&api)
		out, _ := json.Marshal(api.Definitions)
		return string(out), err
	}
	got, err := adapted(`{
		"internal_api.hostRow": {"properties": {"tags": {"items": {"$ref": "#/definitions/storage.Item"}}}},
		"storage.Item": {"type": "integer"},
		"github_com_x_alerts.Item": {},
		"ops.List-storage_Item": {"allOf": [{"$ref": "#/definitions/internal_api.hostRow"}]}
	}`)
	const want = `{"AlertsItem":{"x-go-type":"github_com_x_alerts.Item"},` +
		`"HostRow":{"properties":{"tags":{"items":{"$ref":"#/definitions/StorageItem"}}},"x-go-type":"internal_api.hostRow"},` +
		`"ListStorageItem":{"allOf":[{"$ref":"#/definitions/HostRow"}],"x-go-type":"ops.List-storage_Item"},` +
		`"StorageItem":{"type":"integer","format":"int64","x-go-type":"storage.Item"}}`
	if err != nil || got != want {
		t.Errorf("got  %s, %v\nwant %s", got, err, want)
	}
	if _, err := adapted(`{"a.ListItem": {}, "a.List-a_Item": {}, "a.Item": {}}`); err == nil {
		t.Error("accepted two types with one name")
	}
}
