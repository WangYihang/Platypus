package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/hardwareid"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// enrollV2TestSetup wires the enroll-v2 handler with an in-memory DB,
// fresh KEK, pre-minted project + PAT. Returns the router, the raw
// PAT plaintext the agent should present, and the project's CA.
func enrollV2TestSetup(t *testing.T) (*gin.Engine, string, *storage.Project) {
	r, pat, proj, _ := enrollV2TestSetupKey(t)
	return r, pat, proj
}

var testEnrollServerKey link.StaticKey

func init() {
	k, err := link.GenerateStaticKey()
	if err != nil {
		panic(err)
	}
	testEnrollServerKey = k
}

// enrollV2TestSetupKey is enrollV2TestSetup that also returns the
// server key the handler holds.
func enrollV2TestSetupKey(t *testing.T) (*gin.Engine, string, *storage.Project, link.StaticKey) {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return enrollV2TestSetupOn(t, db)
}

// enrollV2TestSetupOn is enrollV2TestSetupKey on db, which the caller
// closes.
func enrollV2TestSetupOn(t *testing.T, db *storage.DB) (*gin.Engine, string, *storage.Project, link.StaticKey) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))

	ctx := context.Background()
	admin := &user.User{
		ID: "user-admin", Username: "admin", PasswordHash: "x",
		Role: user.RoleAdmin, CreatedAt: time.Now().UTC(),
	}
	if err := db.Users().Create(ctx, admin); err != nil {
		t.Fatalf("Users.Create: %v", err)
	}
	proj := &storage.Project{
		ID: "proj-1", Name: "P1", Slug: "p1",
		CreatedAt: time.Now().UTC(), CreatedBy: admin.ID,
	}
	if err := db.Projects().Create(ctx, proj); err != nil {
		t.Fatalf("Projects.Create: %v", err)
	}

	pkiSvc := pki.New(db)
	if _, err := pkiSvc.EnsureCA(ctx, proj.ID, admin.ID); err != nil {
		t.Fatalf("EnsureCA: %v", err)
	}
	enrollSvc := enrollment.New(db).WithPKI(pkiSvc)

	// Mint a single-use PAT bound to this project.
	patRes, err := enrollSvc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID:    proj.ID,
		MaxUses:      1,
		TTL:          time.Hour,
		IssuedByUser: admin.ID,
	})
	if err != nil {
		t.Fatalf("MintEnrollmentToken: %v", err)
	}

	h := NewEnrollV2Handler(enrollSvc, pkiSvc, link.StaticKeys(testEnrollServerKey)).
		WithAllowedHosts(func(h string) bool { return h == "platypus.test" }).WithDB(db)
	r := gin.New()
	RegisterV2AgentEnrollRoute(r, h)
	return r, patRes.PlaintextToken, proj, testEnrollServerKey
}

// postSealedEnroll seals req to serverKey for host, POSTs it, and
// returns the recorder plus the opener for a 200 response.
func postSealedEnroll(t *testing.T, r *gin.Engine, serverKey []byte, host string, req *v2pb.EnrollRequest) (*httptest.ResponseRecorder, *link.EnrollOpener) {
	t.Helper()
	plain, err := proto.Marshal(req)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	body, opener, err := link.SealEnrollRequest(serverKey, host, plain)
	if err != nil {
		t.Fatalf("SealEnrollRequest: %v", err)
	}
	w := httptest.NewRecorder()
	httpReq := httptest.NewRequest(http.MethodPost, "/api/v1/agents/enroll", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", link.ContentTypeEnroll)
	r.ServeHTTP(w, httpReq)
	return w, opener
}

// generateEd25519CSR returns a PEM PKCS#10 CSR signed with a fresh
// Ed25519 key. Subject is left empty — the server ignores it.
func generateEd25519CSR(t *testing.T) (csrPEM []byte, pub ed25519.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, priv)
	if err != nil {
		t.Fatalf("CreateCertificateRequest: %v", err)
	}
	csrPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
	return
}

// Happy path: POST a sealed EnrollRequest with valid PAT + fresh CSR
// → 200 with a sealed response holding a leaf cert signed by the
// project CA and bound to a new agent_id.
func TestEnrollV2_HappyPath(t *testing.T) {
	r, pat, proj, key := enrollV2TestSetupKey(t)
	csrPEM, csrPub := generateEd25519CSR(t)

	w, opener := postSealedEnroll(t, r, key.Public, "platypus.test", &v2pb.EnrollRequest{
		Pat:      pat,
		CsrPem:   csrPEM,
		Hostname: "unit-test-host",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != link.ContentTypeEnroll {
		t.Fatalf("Content-Type = %q", ct)
	}
	if bytes.Contains(w.Body.Bytes(), []byte("CERTIFICATE")) {
		t.Fatal("response body carries the certificate in clear")
	}
	plain, err := opener.Open(w.Body.Bytes())
	if err != nil {
		t.Fatalf("open response: %v", err)
	}
	var resp v2pb.EnrollResponse
	if err := proto.Unmarshal(plain, &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.ProjectId != proj.ID {
		t.Fatalf("project_id = %q; want %q", resp.ProjectId, proj.ID)
	}
	if resp.AgentId == "" {
		t.Fatal("agent_id empty")
	}
	if len(resp.CertPem) == 0 || len(resp.CaPem) == 0 {
		t.Fatal("cert or ca PEM empty")
	}
	if resp.CertExpiresUnix <= time.Now().Unix() {
		t.Fatalf("cert expiry %d is not in the future", resp.CertExpiresUnix)
	}

	// Cert must carry the pubkey from the CSR (not some other key).
	leafBlock, _ := pem.Decode(resp.CertPem)
	leaf, err := x509.ParseCertificate(leafBlock.Bytes)
	if err != nil {
		t.Fatalf("parse leaf: %v", err)
	}
	if !leaf.PublicKey.(ed25519.PublicKey).Equal(csrPub) {
		t.Fatal("leaf pubkey does not match CSR pubkey")
	}
}

// An enrollment that fails after the token was accepted does not use it up:
// the host can try again with the install command it has.
func TestEnrollV2_FailureKeepsTheToken(t *testing.T) {
	r, pat, _, key := enrollV2TestSetupKey(t)
	good, _ := generateEd25519CSR(t)
	enroll := func(csr []byte) int {
		w, _ := postSealedEnroll(t, r, key.Public, "platypus.test", &v2pb.EnrollRequest{Pat: pat, CsrPem: csr, Hostname: "h"})
		return w.Code
	}
	if code := enroll([]byte("not a request")); code != http.StatusBadRequest {
		t.Fatalf("broken request = %d", code)
	}
	if code := enroll(good); code != http.StatusOK {
		t.Errorf("second try with the same token = %d; want 200", code)
	}
	if code := enroll(good); code != http.StatusUnauthorized {
		t.Errorf("after the enrollment the single-use token = %d; want 401", code)
	}
}

// A plaintext (unsealed) protobuf body is refused without touching
// the PAT.
func TestEnrollV2_PlaintextBodyRefused(t *testing.T) {
	r, pat, _ := enrollV2TestSetup(t)
	csrPEM, _ := generateEd25519CSR(t)
	body, _ := proto.Marshal(&v2pb.EnrollRequest{Pat: pat, CsrPem: csrPEM})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/enroll", bytes.NewReader(body))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400; body = %s", w.Code, w.Body.String())
	}
	// The PAT is still good.
	w, _ = postSealedEnroll(t, r, testEnrollServerKey.Public, "platypus.test", &v2pb.EnrollRequest{Pat: pat, CsrPem: csrPEM})
	if w.Code != http.StatusOK {
		t.Fatalf("PAT burnt by a refused request: status = %d; body = %s", w.Code, w.Body.String())
	}
}

// A request sealed to another server's key is refused with 421.
func TestEnrollV2_WrongServerKey(t *testing.T) {
	r, pat, _ := enrollV2TestSetup(t)
	csrPEM, _ := generateEd25519CSR(t)
	other, _ := link.GenerateStaticKey()
	w, _ := postSealedEnroll(t, r, other.Public, "platypus.test", &v2pb.EnrollRequest{Pat: pat, CsrPem: csrPEM})
	if w.Code != http.StatusMisdirectedRequest {
		t.Fatalf("status = %d; want 421; body = %s", w.Code, w.Body.String())
	}
}

// A server that cannot read its key at the moment says so. The key that the
// install command pins may well be right.
func TestEnrollV2_KeyNotRead(t *testing.T) {
	r := gin.New()
	RegisterV2AgentEnrollRoute(r, NewEnrollV2Handler(nil, pki.New(nil), func(link.KeyID) (link.StaticKey, error) {
		return link.StaticKey{}, context.DeadlineExceeded
	}))
	csrPEM, _ := generateEd25519CSR(t)
	w, _ := postSealedEnroll(t, r, testEnrollServerKey.Public, "platypus.test", &v2pb.EnrollRequest{Pat: "p", CsrPem: csrPEM})
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "another server") {
		t.Fatalf("status = %d; want 503 and nothing about another server; body = %s", w.Code, w.Body.String())
	}
}

// A hostname the server does not answer for is refused with 403.
func TestEnrollV2_HostNotAllowed(t *testing.T) {
	r, pat, _ := enrollV2TestSetup(t)
	csrPEM, _ := generateEd25519CSR(t)
	w, _ := postSealedEnroll(t, r, testEnrollServerKey.Public, "evil.test", &v2pb.EnrollRequest{Pat: pat, CsrPem: csrPEM})
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d; want 403; body = %s", w.Code, w.Body.String())
	}
}

// Malformed request body → 400 without touching the PAT.
func TestEnrollV2_MalformedBody(t *testing.T) {
	r, _, _ := enrollV2TestSetup(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/enroll",
		bytes.NewReader([]byte("not a sealed request")))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400; body = %s", w.Code, w.Body.String())
	}
}

// Bogus PAT → 401.
func TestEnrollV2_InvalidPAT(t *testing.T) {
	r, _, _ := enrollV2TestSetup(t)
	csrPEM, _ := generateEd25519CSR(t)
	w, _ := postSealedEnroll(t, r, testEnrollServerKey.Public, "platypus.test", &v2pb.EnrollRequest{
		Pat:    "plt_bogus.deadbeef",
		CsrPem: csrPEM,
	})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; want 401; body = %s", w.Code, w.Body.String())
	}
}

// Missing CSR → 400.
func TestEnrollV2_MissingCSR(t *testing.T) {
	r, pat, _ := enrollV2TestSetup(t)
	w, _ := postSealedEnroll(t, r, testEnrollServerKey.Public, "platypus.test", &v2pb.EnrollRequest{Pat: pat})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400; body = %s", w.Code, w.Body.String())
	}
}

// Control characters in what the agent reports are left out of its
// host's row.
func TestEnrollV2_CleansTexts(t *testing.T) {
	db := storagetest.OpenDB(t)
	r, pat, proj, key := enrollV2TestSetupOn(t, db)
	csrPEM, _ := generateEd25519CSR(t)
	w, _ := postSealedEnroll(t, r, key.Public, "platypus.test", &v2pb.EnrollRequest{
		Pat: pat, CsrPem: csrPEM, Hostname: "unit\x00-test\x1b", ProductName: "Model X\x00",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", w.Code, w.Body.String())
	}
	hosts, err := db.Hosts().ListByProject(context.Background(), storage.AllHosts(), proj.ID)
	if err != nil || len(hosts) != 1 || hosts[0].Hostname != "unit-test" || hosts[0].ProductName != "Model X" {
		t.Fatalf("hosts = %+v, %v", hosts, err)
	}
}

// A token restricted to a machine lets in only that one, and says why it
// refuses. The id is for this check alone: a clone, which has the id of a host
// that is there already, is no conflict and does not wait.
func TestEnrollV2_RestrictedToken(t *testing.T) {
	db := storagetest.OpenDB(t)
	r, free, proj, key := enrollV2TestSetupOn(t, db)
	ctx := context.Background()
	if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID, MachineID: "m-1", Fingerprint: "m-1", AgentID: "original", SeenAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	restricted, err := enrollment.New(db).MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID: proj.ID, IssuedByUser: "user-admin", BindingMachineID: "m-1\n", MaxUses: 2, TTL: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE enrollment_tokens SET auto_approve = 1`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, pat, machineID, refusal string }{
		{"this machine", restricted.PlaintextToken, "m-1", ""},
		{"another machine", restricted.PlaintextToken, "m-2", "restricted to another machine; the machine id of this one is m-2"},
		{"an old agent", restricted.PlaintextToken, "", "the agent did not send a machine id. Use a newer agent"},
		{"a token for any machine", free, "m-1", ""},
	} {
		csrPEM, _ := generateEd25519CSR(t)
		w, _ := postSealedEnroll(t, r, key.Public, "platypus.test", &v2pb.EnrollRequest{Pat: tc.pat, CsrPem: csrPEM, TokenMachineId: tc.machineID})
		if tc.refusal == "" && w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", tc.name, w.Code, w.Body)
		}
		if tc.refusal != "" && (w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), tc.refusal)) {
			t.Errorf("%s: %d %s; want 401 with %q", tc.name, w.Code, w.Body, tc.refusal)
		}
	}
	hosts, err := db.Hosts().ListByProject(ctx, storage.AllHosts(), proj.ID)
	if err != nil || len(hosts) != 3 {
		t.Fatalf("%d hosts, %v; want 3", len(hosts), err)
	}
	for _, h := range hosts {
		if h.AgentID != "original" && (h.ConflictHostID != "" || h.ApprovalStatus != storage.HostApprovalApproved) {
			t.Errorf("enrolled host: conflict with %q, %s", h.ConflictHostID, h.ApprovalStatus)
		}
	}
}

// The agent is not told that a host with its hardware is there already.
func TestEnrollV2_HardwareMatchIsNotTold(t *testing.T) {
	db := storagetest.OpenDB(t)
	r, first, proj, key := enrollV2TestSetupOn(t, db)
	const known = "4c4c4544-0051-3510-8051-b4c04f4a4d32"
	old, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: proj.ID, AgentID: "old", MachineID: "m-old", Fingerprint: "f-old", SeenAt: time.Now().Add(-2 * time.Hour),
		InitialApproval: storage.HostApprovalApproved, Hardware: hardwareid.Values{UUID: known},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := enrollment.New(db).MintEnrollmentToken(context.Background(), enrollment.MintEnrollmentTokenInput{
		ProjectID: proj.ID, MaxUses: 1, TTL: time.Hour, IssuedByUser: "user-admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	enroll := func(pat, name, uuid, wantConflict string) *v2pb.EnrollResponse {
		t.Helper()
		csr, _ := generateEd25519CSR(t)
		w, opener := postSealedEnroll(t, r, key.Public, "platypus.test", &v2pb.EnrollRequest{
			Pat: pat, CsrPem: csr, Hostname: name, MachineId: "m-" + name, Hardware: &v2pb.MachineHardware{Uuid: uuid},
		})
		plain, err := opener.Open(w.Body.Bytes())
		if err != nil {
			t.Fatalf("status %d: %v", w.Code, err)
		}
		var resp v2pb.EnrollResponse
		if err := proto.Unmarshal(plain, &resp); err != nil {
			t.Fatal(err)
		}
		if h, err := db.Hosts().GetByAgentID(context.Background(), resp.AgentId); err != nil || h.ConflictHostID != wantConflict {
			t.Fatalf("host of %s = %+v, %v; want conflict %q", name, h, err, wantConflict)
		}
		// These differ for every agent.
		if len(resp.CertPem) == 0 || resp.CertExpiresUnix == 0 {
			t.Fatalf("no certificate for %s", name)
		}
		resp.CertPem, resp.AgentId, resp.CertExpiresUnix = nil, "", 0
		return &resp
	}
	with := enroll(first, "same", known, old.ID)
	if without := enroll(second.PlaintextToken, "other", "11112222-3333-4444-5555-666677778888", ""); !proto.Equal(with, without) {
		t.Fatalf("answer with a match %v, without %v", with, without)
	}
}
