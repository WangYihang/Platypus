package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What a new host gets with a join key, and what it is told when it gets
// nothing.
func TestEnrollV2_JoinKey(t *testing.T) {
	db := storagetest.OpenDB(t)
	r, _, proj, serverKey := enrollV2TestSetupOn(t, db)
	ctx := t.Context()
	mint := func(uses int, networks ...string) (token, id string) {
		t.Helper()
		text, k, err := enrollment.New(db).MintJoinKey(ctx, enrollment.MintJoinKeyInput{
			ProjectID: proj.ID, IssuedByUser: "user-admin", TTL: time.Hour, MaxUses: uses, ServerKey: link.EncodeServerKey(serverKey.Public),
			Join: storage.JoinKey{ServerEndpoint: "platypus.test:9443", Networks: networks, Tags: [][2]string{{"env", "prod"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		key, err := joinkey.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		return key.Token, k.TokenID
	}
	ask := func(token string, csr []byte, hostname string) (int, string, *v2pb.EnrollResponse) {
		t.Helper()
		w, opener := postSealedEnroll(t, r, serverKey.Public, "platypus.test", &v2pb.EnrollRequest{Pat: token, CsrPem: csr, Hostname: hostname})
		if w.Code != http.StatusOK {
			return w.Code, strings.TrimSpace(w.Body.String()), nil
		}
		plain, err := opener.Open(w.Body.Bytes())
		resp := &v2pb.EnrollResponse{}
		if err != nil || proto.Unmarshal(plain, resp) != nil {
			t.Fatalf("answer: %v", err)
		}
		return w.Code, "", resp
	}
	refused := func(token, why string) {
		t.Helper()
		csr, _ := generateEd25519CSR(t)
		if code, text, _ := ask(token, csr, "x"); code != http.StatusUnauthorized || !strings.Contains(text, why) {
			t.Errorf("%d %q, want %q", code, text, why)
		}
	}

	token, id := mint(2)
	refused(token, "switched off in the project")
	if err := db.Projects().SetJoinEnabled(ctx, proj.ID, true); err != nil {
		t.Fatal(err)
	}
	rec := activity.New(db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	csr, _ := generateEd25519CSR(t)
	_, _, first := ask(token, csr, "clone")
	if first == nil || first.ServerEndpoint != "platypus.test:9443" || first.ProjectId != proj.ID {
		t.Fatalf("answer: %+v", first)
	}
	host, err := db.Hosts().GetByAgentID(ctx, first.AgentId)
	if err != nil || host.ApprovalStatus != storage.HostApprovalApproved {
		t.Fatalf("host: %+v, %v", host, err)
	}
	if tags, err := db.HostAnnotations().Tags(ctx, host.ID); err != nil || len(tags) != 1 || tags[0].Key != "env" || tags[0].Value != "prod" {
		t.Errorf("tags: %+v, %v", tags, err)
	}

	// The same request again: the same host and certificate, and no use.
	if _, _, again := ask(token, csr, "clone"); again == nil || again.AgentId != first.AgentId || !slices.Equal(again.CertPem, first.CertPem) || !slices.Equal(again.CaPem, first.CaPem) {
		t.Errorf("again: %+v", again)
	}
	rec.Close()
	activity.SetRecorder(nil)
	if rows, _, err := db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"agent.enroll"}}); err != nil || len(rows) != 1 {
		t.Errorf("%d rows in the activity log for a request that came twice, want 1 (%v)", len(rows), err)
	}
	// A clone, with the same name, is a host of its own.
	other, _ := generateEd25519CSR(t)
	if _, _, clone := ask(token, other, "clone"); clone == nil || clone.AgentId == first.AgentId {
		t.Errorf("clone: %+v", clone)
	}
	refused(token, "for as many hosts as it allows")
	if k, err := db.EnrollmentTokens().Get(ctx, id); err != nil || k.Uses != 2 {
		t.Errorf("uses = %+v, %v", k, err)
	}
	// Not for a host that was removed since.
	if err := db.Hosts().Archive(ctx, host.ID, "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code, text, _ := ask(token, csr, "clone"); code != http.StatusForbidden {
		t.Errorf("a removed host: %d %q", code, text)
	}

	token, id = mint(9)
	if err := db.EnrollmentTokens().Revoke(ctx, id, "user-admin", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	refused(token, "was revoked")
	token, id = mint(9)
	if _, err := db.ExecContext(ctx, `UPDATE enrollment_tokens SET expires_at = ? WHERE token_id = ?`, time.Now().UTC().Add(-time.Minute), id); err != nil {
		t.Fatal(err)
	}
	refused(token, "has expired")
	token, _ = mint(9, "10.0.0.0/8")
	refused(token, "does not allow hosts from 192.0.2.1")
	token, _ = mint(9, "192.0.2.0/24") // where httptest is
	mine, _ := generateEd25519CSR(t)
	if _, text, ok := ask(token, mine, "x"); ok == nil {
		t.Errorf("from a network that is allowed: %s", text)
	}
}
