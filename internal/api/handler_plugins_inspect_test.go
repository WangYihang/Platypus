package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
)

func postInspect(t *testing.T, body any) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/inspect", InspectPluginManifest)
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/inspect", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestInspectPluginManifest(t *testing.T) {
	_, pk, err := agentplugin.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	manifest := strings.Replace(systemTestManifest, "0000000000000000", agentplugin.HumanKeyID(pk), 1)
	code, out := postInspect(t, map[string]string{
		"manifest_b64":     base64.StdEncoding.EncodeToString([]byte(manifest)),
		"publisher_pubkey": agentplugin.EncodePublicKey(pk, ""),
	})
	if code != http.StatusOK || out["plugin_id"] != "com.platypus.sys-test" || out["version"] != "1.0.0" ||
		out["publisher_key_id"] != agentplugin.HumanKeyID(pk) || out["key_id_error"] != nil {
		t.Fatalf("code=%d out=%v", code, out)
	}
	caps, _ := out["capabilities"].([]any)
	if len(caps) != 1 || caps[0].(map[string]any)["family"] != "log" {
		t.Fatalf("capabilities = %v", out["capabilities"])
	}
}

func TestInspectPluginManifestKeyMismatch(t *testing.T) {
	_, pk, err := agentplugin.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	code, out := postInspect(t, map[string]string{
		"manifest_b64":     base64.StdEncoding.EncodeToString([]byte(systemTestManifest)),
		"publisher_pubkey": agentplugin.EncodePublicKey(pk, ""),
	})
	if code != http.StatusOK || !strings.Contains(out["key_id_error"].(string), "but this public key is "+agentplugin.HumanKeyID(pk)) {
		t.Fatalf("code=%d out=%v", code, out)
	}
}

func TestInspectPluginManifestRejects(t *testing.T) {
	for name, body := range map[string]map[string]string{
		"missing":   {},
		"not b64":   {"manifest_b64": "%%%"},
		"bad yaml":  {"manifest_b64": base64.StdEncoding.EncodeToString([]byte("id: [x"))},
		"bad key":   {"manifest_b64": base64.StdEncoding.EncodeToString([]byte(systemTestManifest)), "publisher_pubkey": "nope"},
		"too large": {"manifest_b64": strings.Repeat("A", maxInspectBody+4)},
	} {
		if code, out := postInspect(t, body); code != http.StatusBadRequest || out["error"] == nil {
			t.Errorf("%s: code=%d out=%v", name, code, out)
		}
	}
}
