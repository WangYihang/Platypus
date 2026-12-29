package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// This drives the real REST route /agents/bulk/plugin_call against a real
// agent running the shipped sys-file-caps-linux plugin, as a caller that holds
// rpc:invoke but not hosts:exec. list_file_caps takes a `roots` argument that
// the plugin passes to getcap on the host; the server now refuses that
// argument. The trial shows, with a plain directory (no crafted value), that
// before the change the caller chose what getcap scanned on the host, and that
// after it the request is a 400 and the plugin is never reached.
//
// The assertions follow whether the server-side check is present
// (core.CheckPluginCall), so the one test states both the old and the new
// behaviour: run it as is for "after", and with the check disabled for
// "before".
func TestPluginArgumentTrialOverREST(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sys-file-caps-linux is linux-only")
	}
	if getcapPath() == "" || setcapPath() == "" {
		t.Skip("needs getcap and setcap on the host")
	}

	reg := installFileCapsForTrial(t)
	var pluginCalls atomic.Int32
	env := setupBulkRPC(t, []string{"ag-trial"}, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		pc := req.GetPluginCall()
		if pc == nil {
			return &v2pb.RpcResponse{}
		}
		if pc.GetMethod() == "list_file_caps" {
			pluginCalls.Add(1)
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: reg.Invoke(context.Background(), pc)}}
	})

	// A caller with rpc:invoke only — no hosts:exec.
	token := rpcOnlyCaller(t, env.db, env.projectID)

	// A plain directory with one file that carries a capability, so a scan
	// of exactly this directory is observable in the answer.
	dir := t.TempDir()
	bin := filepath.Join(dir, "marked")
	if data, err := os.ReadFile("/bin/true"); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(setcapPath(), "cap_net_raw+ep", bin).CombinedOutput(); err != nil {
		t.Skipf("setcap unavailable in this sandbox: %v (%s)", err, out)
	}

	fixActive := core.CheckPluginCall("com.platypus.sys-file-caps-linux", "list_file_caps", []byte(`{"roots":["/x"]}`)) != nil
	t.Logf("server-side argument check active: %v", fixActive)

	call := func(t *testing.T, payload string) (int, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"agent_ids": []string{"ag-trial"},
			"plugin_id": "com.platypus.sys-file-caps-linux",
			"method":    "list_file_caps",
			"payload":   []byte(payload), // REST payload is base64-encoded bytes
		})
		req, _ := http.NewRequest(http.MethodPost, env.srv.URL+env.prefix+"/plugin_call", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}

	// 1. The call that names roots.
	pluginCalls.Store(0)
	status, rootsBody := call(t, `{"roots":[`+jsonStr(dir)+`],"include_allowlisted":true}`)
	if fixActive {
		if status != http.StatusBadRequest {
			t.Errorf("roots call: status %d, want 400 — body %s", status, rootsBody)
		}
		if n := pluginCalls.Load(); n != 0 {
			t.Errorf("roots call reached the host %d times; want 0", n)
		}
		if ran := scannedMarked(rootsBody); ran {
			t.Errorf("the host scanned the chosen directory; want not")
		}
	} else {
		if status != http.StatusOK {
			t.Errorf("roots call (check off): status %d, want 200 — body %s", status, rootsBody)
		}
		if n := pluginCalls.Load(); n != 1 {
			t.Errorf("roots call (check off) reached the host %d times; want 1", n)
		}
		if !scannedMarked(rootsBody) {
			t.Errorf("check off: the chosen directory was not scanned — body %s", rootsBody)
		}
	}

	// 2. The same method with no roots still works (the web page path).
	pluginCalls.Store(0)
	status, okBody := call(t, `{"include_allowlisted":true}`)
	if status != http.StatusOK || pluginCalls.Load() != 1 {
		t.Errorf("no-roots call: status %d, calls %d, body %s", status, pluginCalls.Load(), okBody)
	}
}

// scannedMarked reports whether the answer lists the file the trial marked,
// which only a scan of the chosen directory finds.
func scannedMarked(body string) bool {
	var out BulkPluginCallResponse
	if json.Unmarshal([]byte(body), &out) != nil {
		return false
	}
	for _, r := range out.Results {
		var fc v2pb.FileCapsListResponse
		if json.Unmarshal(r.Payload, &fc) == nil {
			for _, e := range fc.GetEntries() {
				if filepath.Base(e.GetPath()) == "marked" {
					return true
				}
			}
		}
	}
	return false
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }

func getcapPath() string { return firstExisting("/sbin/getcap", "/usr/sbin/getcap") }
func setcapPath() string { return firstExisting("/sbin/setcap", "/usr/sbin/setcap") }
func firstExisting(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// rpcOnlyCaller is a project member whose role holds rpc:invoke and nothing
// else, and a session token for them.
func rpcOnlyCaller(t *testing.T, db *storage.DB, projectID string) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.Roles().Create(ctx, &storage.Role{Slug: "rpc-only", Name: "rpc-only", IsProject: true, CreatedAt: now, UpdatedAt: now},
		[]string{string(authz.RPCInvoke)}); err != nil {
		t.Fatal(err)
	}
	u := seedUserForAPITest(t, db, "rpc-only-user", user.RoleViewer)
	if err := db.Projects().AddMember(ctx, projectID, u.ID, user.Role("rpc-only")); err != nil {
		t.Fatal(err)
	}
	return mintSessionForTest(t, db, u)
}
