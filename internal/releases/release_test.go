package releases

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseRelease(t *testing.T) {
	good := Release{
		Version: "v2.1.0", Schema: 120, SchemaRequires: 65, SecureFrom: "v2.0.0",
		Images: map[string]string{"server": "sha256:" + strings.Repeat("a", 64)},
	}
	for name, change := range map[string]func(*Release){
		"":                      func(*Release) {},
		"not of v2.1.0":         func(r *Release) { r.Version = "v2.0.0" },
		"secure_from":           func(r *Release) { r.SecureFrom = "v2.1.1" },
		"schema versions":       func(r *Release) { r.SchemaRequires = 121 },
		"\"latest\" is not a d": func(r *Release) { r.Images = map[string]string{"server": "latest"} },
	} {
		r := good
		change(&r)
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		_, err = ParseRelease(raw, "v2.1.0")
		if name == "" && err != nil || name != "" && (err == nil || !strings.Contains(err.Error(), name)) {
			t.Errorf("%q: %v", name, err)
		}
	}
}
