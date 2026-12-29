package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/core"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// isAnswer reports whether body answers status as want says. want is the
// body of a success; of an error it is the text, or a JSON object with
// the text in "error": that body must have the common shape, with a code
// that belongs to status.
func isAnswer(status int, body, want string) bool {
	if status < 400 {
		return body == want
	}
	var w struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(want), &w) == nil {
		want = w.Error
	}
	b, ok := errorOf(status, body)
	return ok && b.Error == want
}

// errorOf decodes the body of an error, and reports whether it has a text
// and a code of the list whose status is status.
func errorOf(status int, body string) (apierror.Body, bool) {
	var b apierror.Body
	if json.Unmarshal([]byte(body), &b) != nil || b.Error == "" {
		return b, false
	}
	for _, c := range apierror.Codes {
		if c.Code == b.Code {
			return b, c.Status == status
		}
	}
	return b, false
}

// mountAPI mounts every documented route group, and the undocumented ones
// beside them, on the engine the server uses. No agent is connected.
func mountAPI(t *testing.T) (*gin.Engine, *agentRouteFixture) {
	t.Helper()
	t.Setenv(cryptobox.EnvVar, strings.Repeat("0123456789abcdef", 4))
	f := newAgentRouteFixture(t, "err-agent")
	db, rbac, links := f.DB, f.RBAC, core.NewAgentLinkService()
	pkiSvc := pki.New(db)
	enroll := enrollment.New(db).WithPKI(pkiSvc)
	hosts := NewHostsHandler(db).WithAgentLinks(links)
	reg := settings.New(db, nil)
	runner := resumable.New(db, twoSegmentInvoker{}, nil)
	catalog := corepkg.New(db.Pool, "")
	auth := NewAuth()
	auth.SetOpaqueVerifier(rbac.verifier)

	r := CreateRESTfulAPIServer()
	RegisterV1Routes(r, auth)
	RegisterV1AuthRoutes(r, NewAuthHandler(db, rbac.verifier, "boot"), NewUsersHandler(db), rbac)
	RegisterV1ProjectsRoutes(r, NewProjectsHandler(db), rbac)
	RegisterV1HostsRoutes(r, hosts, rbac)
	RegisterV1DisplayRoutes(r, NewDisplayHandler(rbac), rbac)
	RegisterV1HostLogsRoutes(r, NewHostLogsHandler(db, logingest.New(logingest.Options{}, nil)), rbac)
	RegisterV1HostPreparationRoutes(r, NewHostPreparationHandler(NewAgentLinkHandler(links, nil, nil).WithDB(db)), rbac)
	RegisterV1ConfigAuditRoutes(r, hosts, rbac)
	RegisterV1ResumableJobRoutes(r, NewResumableJobsHandler(db, runner), rbac)
	RegisterV1SecurityFindingsRoutes(r, NewSecurityFindingsHandler(db), rbac)
	RegisterV1ScriptRoutes(r, links, rbac, nil)
	RegisterV1InspectionRoutes(r, rbac, func(string) {})
	RegisterV1AlertRoutes(r, rbac, func(string) {}, alerts.NewChannels(db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil))
	RegisterV1ProjectSessionsRoutes(r, NewSessionsV2Handler(links), rbac)
	RegisterV1EnrollmentTokenRoutes(r, NewEnrollmentTokensHandler(db, enroll), rbac)
	RegisterV1EnrollmentPresetRoutes(r, NewEnrollmentPresetsHandler(db, nil), rbac)
	RegisterV1ProjectSecretRoutes(r, NewProjectSecretsHandler(db, nil), rbac)
	RegisterV1AccountPATRoutes(r, NewAccountPATHandler(db, rbac.verifier), rbac)
	RegisterV1AccessDocumentRoutes(r, NewAccessDocumentsHandler(db), rbac)
	RegisterV1AdminRolesRoutes(r, NewAdminRolesHandler(db), rbac)
	RegisterV1InstallTokenRoutes(r, NewInstallTokensHandler(db, enroll, nil), rbac)
	RegisterV1SystemPluginsRoutes(r, NewSystemPluginsHandler(nil), rbac)
	RegisterV1AgentUpgradeRoutes(r, NewAgentUpgradeHandler(links), rbac)
	RegisterV2BulkRPCRoutes(r, links, rbac, nil)
	RegisterV1FleetUpgradeRoutes(r, fleetHandlerForAuthzTest(db, links), rbac)
	RegisterV1AgentPluginRoutes(r, NewAgentPluginsHandler(links), rbac)
	RegisterV1PluginPublisherRoutes(r, rbac)
	RegisterV1MarketplaceRoutes(r, NewMarketplaceHandler(catalog), rbac)
	RegisterV2TerminalRoute(r, links, rbac, nil, share.NewHub())
	RegisterV1ShareRoutes(r, rbac, share.NewHub(), nil, FileArchiveDeps{Service: links, PreviewSigner: signerForTests(t)})
	tunnels := operations.NewTunnels(db, links, settings.New(db, nil))
	RegisterV1TunnelRoutes(r, rbac, tunnels)
	RegisterV1DesktopRoutes(r, rbac, operations.NewDesktops(db, links, settings.New(db, nil), tunnels, nil), share.NewHub())
	RegisterV1SSHRoutes(r, rbac, operations.NewSSHHosts(links, tunnels, nil))
	RegisterV1RelayRoutes(r, rbac, nil)
	RegisterV1DirectPolicyRoutes(r, rbac, reg)
	RegisterV1JoinKeyRoutes(r, rbac, JoinKeyDeps{DB: db, Enrollment: enroll})
	RegisterV1RecordingRoutes(r, NewRecordingsHandler(nil), rbac)
	RegisterV2FileRoutes(r, links, rbac, nil)
	cancels := NewTransferCancelRegistry()
	RegisterV2FileArchiveRoutes(r, FileArchiveDeps{Service: links, RBAC: rbac, Cancels: cancels, PreviewSigner: signerForTests(t)})
	RegisterV1TransferRoutes(r, TransferRoutesDeps{DB: db, RBAC: rbac, Cancels: cancels})
	RegisterV2AgentRPCRoutes(r, links, rbac)
	RegisterV1ActivitiesRoutes(r, NewActivitiesHandler(db), rbac)
	RegisterV1CARoutes(r, NewCAHandler(db, pkiSvc), rbac)
	RegisterV1TopologyRoutes(r, NewTopologyHandler(db), rbac)
	RegisterV1IPInfoRoutes(r, NewIPInfoHandler(), rbac)
	RegisterV1AdminSettingsRoutes(r, NewAdminSettingsHandler(reg), rbac)
	RegisterV1RestoreRoutes(r, NewAuthHandler(db, rbac.verifier, "boot").WithRestores(backup.NewIncoming(&config.Options{DataDir: t.TempDir()})))
	RegisterV1ServerBackupRoutes(r, operations.NewServerBackups(backup.NewJobs(&config.Options{DataDir: t.TempDir()}, db)), nil, nil, rbac)
	RegisterMCPInfoRoute(r, rbac, MCPOffer{})
	return r, f
}

// TestErrorsHaveOneShape: each route, asked without a token, with a bad
// one and by an administrator with input that makes no sense, answers an
// error in the common shape or no error at all.
func TestErrorsHaveOneShape(t *testing.T) {
	r, f := mountAPI(t)
	call := func(method, path, token, body string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	admin, err := f.DB.Users().GetByUsername(t.Context(), "agent-route-admin")
	if err != nil {
		t.Fatal(err)
	}
	param, pathParam := regexp.MustCompile(`[:*](\w+)`), regexp.MustCompile(`\{\w+\}`)
	spec := specOperations(t)
	mounted, codes, undescribed := map[string]bool{}, map[apierror.Code]int{}, map[string]bool{}
	for _, route := range r.Routes() {
		mounted[route.Method+" "+param.ReplaceAllString(route.Path, "{}")] = true
		inProject := strings.Replace(route.Path, ":pid", f.ProjectID, 1)
		onAgent := strings.Replace(inProject, ":agent_id", f.AgentID, 1)
		for _, c := range []struct{ name, path, token, body string }{
			{"no token", route.Path, "", ""},
			{"bad token", route.Path, "pst_nope", ""},
			{"nothing exists", route.Path, "admin", ""},
			{"junk body", inProject, "admin", "junk"},
			{"empty object", onAgent, "admin", "{}"},
			{"junk query", onAgent + "?limit=junk&cursor=junk&path=/x&since=junk", "admin", ""},
		} {
			if c.token == "admin" { // one each: some routes end the session
				c.token = mintSessionForTest(t, f.DB, admin)
			}
			status, body := call(route.Method, param.ReplaceAllString(c.path, "nope"), c.token, c.body)
			if status < 400 {
				continue
			}
			b, ok := errorOf(status, body)
			codes[b.Code]++
			switch {
			case !ok:
				t.Errorf("%s %s, %s: %d %q is not the common error", route.Method, route.Path, c.name, status, body)
			case b.Code == apierror.CodeInternal:
				t.Errorf("%s %s, %s: internal error", route.Method, route.Path, c.name)
			}
			if op, ok := spec[route.Method+" "+param.ReplaceAllString(route.Path, "{$1}")]; ok && c.token == "" && (status == http.StatusUnauthorized) != (len(op.Security) > 0) {
				t.Errorf("%s %s answers %d without a token; its description says otherwise (@Security)", route.Method, route.Path, status)
			}
			// 401 is described once, for all.
			if op, ok := spec[route.Method+" "+param.ReplaceAllString(route.Path, "{$1}")]; ok && status != http.StatusUnauthorized {
				if _, ok := op.Responses[strconv.Itoa(status)]; !ok {
					undescribed[fmt.Sprintf("%s %s answers %d (%s), which its description lacks", route.Method, route.Path, status, body)] = true
				}
			}
		}
	}
	for _, c := range []apierror.Code{apierror.CodeUnauthenticated, apierror.CodeInvalidArgument, apierror.CodeNotFound, apierror.CodeOffline, apierror.CodeNotConfigured} {
		if codes[c] == 0 {
			t.Errorf("no route answered %s: %v", c, codes)
		}
	}

	for problem := range undescribed {
		t.Error(problem)
	}
	for route := range spec {
		if !mounted[pathParam.ReplaceAllString(route, "{}")] {
			t.Errorf("%s is documented but not tested here: mount it in mountAPI", route)
		}
	}
}

// TestInternalErrorsStayInside: what failed inside goes to the log, and
// the client gets a fixed text.
func TestInternalErrorsStayInside(t *testing.T) {
	cause := errors.New("open /var/lib/platypus/x.db: SELECT secret FROM t")
	r := CreateRESTfulAPIServer()
	r.GET("/wrapped", func(c *gin.Context) {
		writeError(c, &operations.Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: cause})
	})
	r.GET("/plain", func(c *gin.Context) { writeError(c, cause) })
	r.GET("/panic", func(*gin.Context) { panic(cause) })
	for _, path := range []string{"/wrapped", "/plain", "/panic"} {
		w := httptest.NewRecorder()
		logged := captureLog(t)
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if b, ok := errorOf(w.Code, w.Body.String()); !ok || b != (apierror.Body{Error: apierror.InternalText, Code: apierror.CodeInternal}) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if path != "/panic" && !strings.Contains(logged(), "SELECT secret") {
			t.Errorf("%s: the log lacks the cause: %s", path, logged())
		}
	}
}

// A client that left is no fault of the server.
func TestErrorAfterTheClientLeft(t *testing.T) {
	logged := captureLog(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx, leave := context.WithCancel(t.Context())
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	err := &operations.Error{Kind: apierror.CodeInternal, Msg: "read the second factor", Err: errors.New("interrupted")}
	writeError(c, err)
	leave()
	writeError(c, err)
	if lines := strings.Split(logged(), "\n"); !strings.Contains(lines[0], "level=ERROR") || !strings.Contains(lines[1], "level=INFO") {
		t.Errorf("logged %q", lines)
	}
}

// TestRetryAfterIsKnown: the header is there when the server knows a
// time, in whole seconds rounded up, and never invented.
func TestRetryAfterIsKnown(t *testing.T) {
	r := gin.New()
	var err error
	r.GET("/", func(c *gin.Context) { writeError(c, err) })
	limited := operations.Errorf(apierror.CodeRateLimited, "x")
	limited.RetryAfter = 1200 * time.Millisecond
	for want, e := range map[string]error{
		"2": limited,
		"":  operations.Errorf(apierror.CodeNotConfigured, "x"),
	} {
		err = e
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if got := w.Header().Get("Retry-After"); got != want {
			t.Errorf("%v: Retry-After %q, want %q", e, got, want)
		}
	}
}

// TestErrorFields: the codes that add fields to the common ones.
func TestErrorFields(t *testing.T) {
	r := gin.New()
	var err error
	r.GET("/", func(c *gin.Context) { writeError(c, err) })
	for _, tc := range []struct {
		want string
		err  error
	}{
		{`"code":"already_running","active_job_id":"j1"}`, &operations.Error{Kind: apierror.CodeAlreadyRunning, Msg: "x", Err: &operations.ActiveJobError{JobID: "j1"}}},
		{`"code":"plugin_not_installed","plugin_id":"com.x"}`, operations.AgentError("plugin_not_installed: com.x")},
		{`"code":"upstream"}`, operations.AgentError("no such file")},
		{`"code":"needs_agent_upgrade","plugin_id":"p","version":"1","missing":["host_x"]}`, &operations.Error{Kind: apierror.CodeNeedsAgentUpgrade, Msg: "x", Err: &operations.PluginIncompatible{PluginID: "p", Version: "1", Missing: []string{"host_x"}}}},
	} {
		err = tc.err
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if !strings.HasSuffix(w.Body.String(), tc.want) {
			t.Errorf("%v: %s, want …%s", tc.err, w.Body.String(), tc.want)
		}
	}
}
