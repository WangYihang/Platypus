package enrollment_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// logged is the server's log of all tests. It is set before the first one, as
// what they leave running logs too.
var logged lockedLog

type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) count(s string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.buf.String(), s)
}

func TestMain(m *testing.M) {
	log.SetHandler(slog.NewTextHandler(&logged, nil))
	os.Exit(m.Run())
}

// Happy path: admin mints an install artifact → curl consumes it once
// → fresh PAT is usable once → second attempt is already_consumed.
func TestConsumeInstallDownload_HappyPath(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()

	artifact, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		ServerEndpoint: "127.0.0.1:13337",
		TargetOS:       "linux",
		TargetArch:     "amd64",
	})
	if err != nil {
		t.Fatalf("MintInstallArtifact: %v", err)
	}
	if !strings.HasPrefix(artifact.PlaintextDownloadToken, enrollment.InstallPrefix) {
		t.Fatalf("download token missing dl_ prefix: %q", artifact.PlaintextDownloadToken)
	}

	// First curl: should get a minted PAT and a success outcome.
	res, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken,
		enrollment.ConsumeContext{ClientIP: "10.0.0.5", ClientUA: "curl/8.0"})
	if err != nil {
		t.Fatalf("ConsumeInstallDownload: %v", err)
	}
	if res.Outcome != "success" {
		t.Fatalf("Outcome = %q; want success", res.Outcome)
	}
	if res.PATPlaintext == "" || !strings.HasPrefix(res.PATPlaintext, enrollment.EnrollmentTokenPrefix) {
		t.Fatalf("PATPlaintext missing/malformed: %q", res.PATPlaintext)
	}
	if res.ServerEndpoint != "127.0.0.1:13337" {
		t.Fatalf("ServerEndpoint = %q", res.ServerEndpoint)
	}

	// End-to-end: the minted PAT redeems correctly into an agent session.
	redeem, err := svc.Svc.RedeemEnrollmentToken(ctx, res.PATPlaintext, enrollment.RedeemContext{
		ClientIP: "10.0.0.5", MachineID: "m1",
	})
	if err != nil || redeem.Outcome != "success" {
		t.Fatalf("RedeemEnrollmentToken of freshly minted: %v / %q", err, redeem.Outcome)
	}

	// Replay curl: the install token is consumed; a second attempt is logged
	// as already_consumed and no new PAT is issued.
	second, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken,
		enrollment.ConsumeContext{ClientIP: "attacker"})
	if err != nil {
		t.Fatalf("second ConsumeInstallDownload: %v", err)
	}
	if second.Outcome != "already_consumed" {
		t.Fatalf("second Outcome = %q; want already_consumed", second.Outcome)
	}
	if second.PATPlaintext != "" {
		t.Fatal("second call leaked a PAT plaintext")
	}

	// Audit: both attempts landed in install_download_events, first success
	// then already_consumed.
	events, err := svc.DB().InstallDownloadEvents().ListByDownload(ctx, artifact.DownloadID, 10)
	if err != nil {
		t.Fatalf("ListByDownload: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("event count = %d; want 2", len(events))
	}
	var sawSuccess, sawReplay bool
	for _, e := range events {
		switch e.Outcome {
		case "success":
			sawSuccess = true
		case "already_consumed":
			sawReplay = true
		}
	}
	if !sawSuccess || !sawReplay {
		t.Fatalf("events didn't cover both outcomes: %+v", events)
	}
}

// The plugins chosen for an install link come out of ConsumeInstallDownload
// unchanged.
func TestConsumeInstallDownload_PreservesBaselinePluginIDs(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()

	artifact, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		ServerEndpoint: "127.0.0.1:13337",
		PluginSpecs: []storage.PluginSpec{
			{PluginID: "com.platypus.sys-info"},
			{PluginID: "com.platypus.sys-listdir"},
		},
	})
	if err != nil {
		t.Fatalf("MintInstallArtifact: %v", err)
	}

	res, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken,
		enrollment.ConsumeContext{ClientIP: "10.0.0.5"})
	if err != nil {
		t.Fatalf("ConsumeInstallDownload: %v", err)
	}
	if res.Outcome != "success" {
		t.Fatalf("Outcome = %q; want success", res.Outcome)
	}
	if len(res.PluginSpecs) != 2 ||
		res.PluginSpecs[0].PluginID != "com.platypus.sys-info" ||
		res.PluginSpecs[1].PluginID != "com.platypus.sys-listdir" {
		t.Fatalf("PluginSpecs = %+v", res.PluginSpecs)
	}
}

// Mint without BaselinePluginIDs leaves the consume result with nil
// (vs. []string{}) — the agent's bootstrap distinguishes "no allowlist
// set" from "explicit empty allowlist".
func TestConsumeInstallDownload_NoBaselineYieldsNil(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()

	artifact, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID: proj.ID, IssuedByUser: admin.ID, ServerEndpoint: "127.0.0.1:13337",
	})
	if err != nil {
		t.Fatalf("MintInstallArtifact: %v", err)
	}

	res, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken,
		enrollment.ConsumeContext{ClientIP: "10.0.0.5"})
	if err != nil {
		t.Fatalf("ConsumeInstallDownload: %v", err)
	}
	if res.PluginSpecs != nil {
		t.Fatalf("PluginSpecs = %v; want nil", res.PluginSpecs)
	}
}

func TestConsumeInstallDownload_InvalidSecret_DoesNotMintEnrollmentToken(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()

	artifact, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID: proj.ID, IssuedByUser: admin.ID, ServerEndpoint: "127.0.0.1:13337",
	})
	if err != nil {
		t.Fatalf("MintInstallArtifact: %v", err)
	}

	// Keep the `dl_<id>.` prefix but swap the secret for a different but
	// well-formed base32 run. Using all-'a' works because base32 decodes
	// to zero bytes, guaranteed to mismatch the random secret.
	dot := strings.IndexByte(artifact.PlaintextDownloadToken, '.')
	bad := artifact.PlaintextDownloadToken[:dot+1] + "aaaaaaaaaaaaaaaaaaaa"
	res, err := svc.Svc.ConsumeInstallDownload(ctx, bad, enrollment.ConsumeContext{})
	if err != nil {
		t.Fatalf("ConsumeInstallDownload: %v", err)
	}
	if res.Outcome != "invalid_secret" {
		t.Fatalf("Outcome = %q; want invalid_secret", res.Outcome)
	}
	// The install token is still pending; a subsequent correct curl works.
	good, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken, enrollment.ConsumeContext{})
	if err != nil || good.Outcome != "success" {
		t.Fatalf("follow-up: %v / %q", err, good.Outcome)
	}
}

func TestConsumeInstallDownload_MalformedAndUnknown(t *testing.T) {
	svc := newSvc(t)
	_, _ = bootstrap(t, svc.DB())
	ctx := context.Background()

	if res, err := svc.Svc.ConsumeInstallDownload(ctx, "nope", enrollment.ConsumeContext{}); err != enrollment.ErrMalformed || res.Outcome != "malformed" {
		t.Fatalf("malformed: err=%v outcome=%q", err, res.Outcome)
	}
	res, err := svc.Svc.ConsumeInstallDownload(ctx, "dl_aaaaa.bbbbb", enrollment.ConsumeContext{})
	if err != nil {
		t.Fatalf("unknown_id: err=%v", err)
	}
	if res.Outcome != "unknown_id" {
		t.Fatalf("Outcome = %q; want unknown_id", res.Outcome)
	}
}

func TestConsumeInstallDownload_Expired(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()

	// Negative TTL → already expired at mint. The default input path coerces
	// ttl<=0 to DefaultInstallTTL, so we go via a direct storage write.
	artifact, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID: proj.ID, IssuedByUser: admin.ID, ServerEndpoint: "127.0.0.1:13337",
	})
	if err != nil {
		t.Fatalf("MintInstallArtifact: %v", err)
	}
	// Force-expire via direct UPDATE — a bit ugly but lets us test the
	// classification without waiting for 5 real minutes.
	_, err = svc.DB().Exec(
		`UPDATE install_download_tokens SET expires_at = ? WHERE download_id = ?`,
		time.Now().Add(-time.Hour).UTC(), artifact.DownloadID)
	if err != nil {
		t.Fatalf("force-expire: %v", err)
	}

	res, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken, enrollment.ConsumeContext{})
	if err != nil {
		t.Fatalf("ConsumeInstallDownload: %v", err)
	}
	if res.Outcome != "expired" {
		t.Fatalf("Outcome = %q; want expired", res.Outcome)
	}
}

// A reusable install link mints a fresh PAT per fetch. Every PAT must
// redeem independently, and each must still recover the install link's
// plugin baseline after later fetches overwrite consumed_pat_id.
func TestConsumeInstallDownload_ReusableLink(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()

	artifact, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID:      proj.ID,
		IssuedByUser:   admin.ID,
		ServerEndpoint: "127.0.0.1:13337",
		MaxUses:        2,
		PluginSpecs: []storage.PluginSpec{
			{PluginID: "com.platypus.sys-info"},
		},
	})
	if err != nil {
		t.Fatalf("MintInstallArtifact: %v", err)
	}
	if artifact.MaxUses != 2 {
		t.Fatalf("artifact.MaxUses = %d; want 2", artifact.MaxUses)
	}

	first, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken,
		enrollment.ConsumeContext{ClientIP: "10.0.0.5"})
	if err != nil {
		t.Fatalf("first ConsumeInstallDownload: %v", err)
	}
	if first.Outcome != "success" {
		t.Fatalf("first Outcome = %q; want success", first.Outcome)
	}
	second, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken,
		enrollment.ConsumeContext{ClientIP: "10.0.0.6"})
	if err != nil {
		t.Fatalf("second ConsumeInstallDownload: %v", err)
	}
	if second.Outcome != "success" {
		t.Fatalf("second Outcome = %q; want success", second.Outcome)
	}
	if first.PATPlaintext == second.PATPlaintext {
		t.Fatal("reusable install link reissued the same PAT")
	}

	// Both PATs remain redeemable; the first is redeemed after the
	// second fetch has already overwritten consumed_pat_id.
	r1, err := svc.Svc.RedeemEnrollmentToken(ctx, first.PATPlaintext, enrollment.RedeemContext{
		ClientIP: "10.0.0.5", MachineID: "m1",
	})
	if err != nil || r1.Outcome != "success" {
		t.Fatalf("Redeem first PAT: %v / %q", err, r1.Outcome)
	}
	if len(r1.PluginSpecs) != 1 || r1.PluginSpecs[0].PluginID != "com.platypus.sys-info" {
		t.Fatalf("first PluginSpecs = %+v", r1.PluginSpecs)
	}
	r2, err := svc.Svc.RedeemEnrollmentToken(ctx, second.PATPlaintext, enrollment.RedeemContext{
		ClientIP: "10.0.0.6", MachineID: "m2",
	})
	if err != nil || r2.Outcome != "success" {
		t.Fatalf("Redeem second PAT: %v / %q", err, r2.Outcome)
	}
	if len(r2.PluginSpecs) != 1 || r2.PluginSpecs[0].PluginID != "com.platypus.sys-info" {
		t.Fatalf("second PluginSpecs = %+v", r2.PluginSpecs)
	}

	third, err := svc.Svc.ConsumeInstallDownload(ctx, artifact.PlaintextDownloadToken,
		enrollment.ConsumeContext{ClientIP: "10.0.0.7"})
	if err != nil {
		t.Fatalf("third ConsumeInstallDownload: %v", err)
	}
	if third.Outcome != "already_consumed" {
		t.Fatalf("third Outcome = %q; want already_consumed", third.Outcome)
	}
}

// A download that the database refuses leaves no enrollment token that works,
// and the server's log says what could not be recorded.
func TestConsumeInstallDownload_ErrorRevokesTheToken(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := context.Background()
	before := logged.count("install.download_not_recorded")
	for _, q := range []string{
		`CREATE UNIQUE INDEX one_client ON install_download_tokens(consumed_ua)`, // refuses the second one
		`DROP TABLE install_download_events`,
	} {
		if _, err := svc.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"success", "error"} {
		link, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
			ProjectID: proj.ID, IssuedByUser: admin.ID, ServerEndpoint: "127.0.0.1:13337",
		})
		if err != nil {
			t.Fatal(err)
		}
		if res, err := svc.Svc.ConsumeInstallDownload(ctx, link.PlaintextDownloadToken, enrollment.ConsumeContext{ClientUA: "curl"}); res.Outcome != want {
			t.Fatalf("%s, %v; want %s", res.Outcome, err, want)
		}
	}
	works, _, err := svc.DB().EnrollmentTokens().ListByProject(ctx, proj.ID, false, storage.PageOpts{})
	if err != nil || len(works) != 1 {
		t.Errorf("%d tokens work, %v; want that of the first download", len(works), err)
	}
	if n := logged.count("install.download_not_recorded") - before; n != 2 {
		t.Errorf("%d of 2 lost records are in the log", n)
	}
}

// Who has an old link or the key of the server can ask as often as they like.
func TestRefusalsLeaveOneRecord(t *testing.T) {
	svc := newSvc(t)
	admin, proj := bootstrap(t, svc.DB())
	ctx := t.Context()
	seen := map[string]bool{}
	svc.Svc.WithFirstRefusal(func(kind, ip string) bool {
		first := !seen[kind+ip]
		seen[kind+ip] = true
		return first
	})
	link, err := svc.Svc.MintInstallArtifact(ctx, enrollment.MintInstallArtifactInput{
		ProjectID: proj.ID, IssuedByUser: admin.ID, ServerEndpoint: "127.0.0.1:13337",
	})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("é", 4000)
	for range 3 {
		_, _ = svc.Svc.ConsumeInstallDownload(ctx, link.PlaintextDownloadToken, enrollment.ConsumeContext{})
		for _, token := range []string{long, enrollment.EnrollmentTokenPrefix + long + ".AAAA"} {
			_, _ = svc.Svc.RedeemEnrollmentToken(ctx, token, enrollment.RedeemContext{Hostname: long, MachineID: long})
		}
	}
	tokens, _, err := svc.DB().EnrollmentTokens().ListByProject(ctx, proj.ID, true, storage.PageOpts{})
	if err != nil || len(tokens) != 1 {
		t.Errorf("%d enrollment tokens, %v; want that of the first download", len(tokens), err)
	}
	if events, err := svc.DB().InstallDownloadEvents().ListByDownload(ctx, link.DownloadID, 10); err != nil || len(events) != 2 {
		t.Errorf("%d records of the link, %v; want a success and a refusal", len(events), err)
	}
	activity.GetRecorder().Close() // writes what is waiting
	rows, _, err := svc.DB().Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 50})
	if err != nil || len(rows) != 2 {
		t.Errorf("%d records of tokens, %v; want a malformed and an unknown one", len(rows), err)
	}
	for _, r := range rows {
		if n := len(r.Meta) + len(r.TargetID) + len(r.TargetLabel) + len(r.ActorTokenID); n > 4096 {
			t.Errorf("%d bytes", n)
		}
	}
}
