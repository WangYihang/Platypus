package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/user"
)

// jsonCall sends a request with a bearer token and decodes the answer.
func jsonCall(t *testing.T, method, url, token, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	JustConfirmed(req, token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.NewDecoder(bytes.NewReader(raw)).Decode(out); err != nil {
			t.Fatalf("%s %s: %d %s: %v", method, url, resp.StatusCode, raw, err)
		}
	}
	return resp.StatusCode
}

// TestMCP_RecordsClient: a token made for an agent has no client until
// one connects over MCP; REST requests and tool calls leave it alone.
func TestMCP_RecordsClient(t *testing.T) {
	env := setupMCP(t, mcpserver.Options{}, echoAgent, nil)
	RegisterV1AccountPATRoutes(env.srv.Config.Handler.(*gin.Engine), NewAccountPATHandler(env.fixture.DB, nil), env.fixture.RBAC)
	pats := env.srv.URL + "/api/v1/account/pat"
	issue := func(body string) (tok issueAccountPATResponse) {
		t.Helper()
		if code := jsonCall(t, "POST", pats, env.fixture.Token, body, &tok); code != http.StatusCreated {
			t.Fatalf("issue: %d", code)
		}
		return tok
	}
	client := func(id string) *string {
		t.Helper()
		var item accountPATListItem
		if code := jsonCall(t, "GET", pats+"/"+id, env.fixture.Token, "", &item); code != http.StatusOK {
			t.Fatalf("get: %d", code)
		}
		return item.MCPClient
	}
	want := func(id, want string) {
		t.Helper()
		if c := client(id); c == nil || *c != want {
			t.Fatalf("client = %v, want %q", c, want)
		}
	}
	agent := issue(`{"name":"a","scopes":["hosts:read"],"mcp":true}`)
	plain := issue(`{"name":"p","scopes":["hosts:read"]}`)
	want(agent.TokenID, "")
	if c := client(plain.TokenID); c != nil {
		t.Fatalf("ordinary token has a client: %q", *c)
	}
	jsonCall(t, "GET", pats, agent.Token, "", nil)
	want(agent.TokenID, "")

	cs := env.connect(t, agent.Token)
	want(agent.TokenID, "test-client/1.0")
	toolNames(t, cs)
	want(agent.TokenID, "test-client/1.0")

	// An older client: the handshake names it, the later requests do not,
	// and do not overwrite the name.
	mcpURL := env.srv.URL + MCPPath
	if code := jsonCall(t, "POST", mcpURL, plain.Token,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_projects","arguments":{}}}`, nil); code != http.StatusOK {
		t.Fatalf("tools/call: %d", code)
	}
	if c := client(plain.TokenID); c != nil {
		t.Fatalf("a tool call recorded %q", *c)
	}
	jsonCall(t, "POST", mcpURL, plain.Token,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"old","version":"0.1"}}}`, nil)
	want(plain.TokenID, "old/0.1")
	jsonCall(t, "POST", mcpURL, plain.Token, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, nil)
	want(plain.TokenID, "old/0.1")
}

func TestMCPInfo(t *testing.T) {
	fixture := newAgentRouteFixture(t, "mcp-info")
	viewer := seedUserForAPITest(t, fixture.DB, "info-viewer", user.RoleViewer)
	if err := fixture.DB.Projects().AddMember(context.Background(), fixture.ProjectID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	get := func(token string, offer MCPOffer) (mcpInfoResponse, map[string]mcpPermission) {
		t.Helper()
		gin.SetMode(gin.TestMode)
		r := gin.New()
		RegisterMCPInfoRoute(r, fixture.RBAC, offer)
		srv := httptest.NewServer(r)
		defer srv.Close()
		var res mcpInfoResponse
		if code := jsonCall(t, "GET", srv.URL+"/api/v1/account/mcp", token, "", &res); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		perms := map[string]mcpPermission{}
		for _, p := range res.Permissions {
			if p.Description == "" || p.Resource == "" {
				t.Errorf("%s has no description", p.Slug)
			}
			perms[p.Slug] = p
		}
		return res, perms
	}

	res, perms := get(fixture.Token, MCPOffer{Enabled: true, URL: "https://x", CAPEM: "pem", Options: mcpserver.Options{AllowExec: true}})
	if !res.Enabled || res.URL != "https://x" || res.CAPEM != "pem" || !res.Settings.Exec || res.Settings.Actions || len(res.Presets) != 3 {
		t.Errorf("info = %+v", res)
	}
	if p := perms["hosts:exec"]; !p.Held || !p.On || p.Setting != "--mcp-allow-exec" {
		t.Errorf("hosts:exec = %+v", p)
	}
	if p := perms["inventory:refresh"]; !p.Held || p.On {
		t.Errorf("inventory:refresh = %+v", p)
	}
	res, perms = get(mintSessionForTest(t, fixture.DB, viewer), MCPOffer{})
	if res.Enabled || !perms["hosts:read"].Held || perms["hosts:exec"].Held || perms["hosts:exec"].On {
		t.Errorf("viewer with MCP off: %+v", res)
	}
}
