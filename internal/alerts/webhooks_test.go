package alerts

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func init() {
	if os.Getenv(cryptobox.EnvVar) == "" {
		_ = os.Setenv(cryptobox.EnvVar, strings.Repeat("5a", 32))
	}
}

// receiver is where the webhooks of a world send to.
type receiver struct {
	*world
	sender *Webhooks
	url    string

	mu     sync.Mutex
	status int
	answer string
	got    []request
}

// failOnLog fails the test when the sender logs, which it does for errors
// it does not return.
type failOnLog struct{ t *testing.T }

func (f failOnLog) Write(p []byte) (int, error) {
	f.t.Errorf("logged: %s", p)
	return len(p), nil
}

type request struct {
	header http.Header
	raw    []byte
	body   webhookBody
}

func newReceiver(w *world) *receiver {
	r := &receiver{world: w, status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		got := request{header: req.Header}
		got.raw, _ = io.ReadAll(req.Body)
		_ = json.Unmarshal(got.raw, &got.body)
		r.got = append(r.got, got)
		rw.WriteHeader(r.status)
		_, _ = rw.Write([]byte(r.answer))
	}))
	w.Cleanup(srv.Close)
	r.url = srv.URL + "/hook"
	r.sender = r.server()
	return r
}

// server is another server's sender on the same database and clock.
func (r *receiver) server() *Webhooks {
	allowed, err := notify.ParseAllowed([]string{"127.0.0.0/8"})
	r.must(err)
	s := NewWebhooks(r.db, notify.NewWebhookClient(allowed), "https://p.example/", slog.New(slog.NewTextHandler(failOnLog{r.T}, nil)))
	s.now = func() time.Time { return r.now }
	return s
}

func (r *receiver) hook(format, key string, rules ...*storage.AlertRule) *storage.AlertWebhook {
	r.Helper()
	h := &storage.AlertWebhook{ProjectID: r.host.ProjectID, Name: format, Format: format, Host: "h", Enabled: true}
	r.must(r.db.Alerts().CreateWebhook(r.Context(), h, storage.WebhookSecrets{URL: r.url, SigningKey: key}, 10, "u-scale", r.now))
	for _, rule := range rules {
		r.must(r.db.Alerts().UpdateRule(r.Context(), rule, &[]string{h.ID}, "u-scale", r.now))
	}
	return h
}

// sent runs the sender after d and returns the new messages.
func (r *receiver) sent(d time.Duration) []request {
	r.Helper()
	r.now = r.now.Add(d)
	before := len(r.got)
	r.must(r.sender.Send(r.Context()))
	return r.got[before:]
}

func (r *receiver) raise(rule *storage.AlertRule, subjects ...string) {
	r.Helper()
	var c storage.AlertChanges
	for _, s := range subjects {
		c.Raise = append(c.Raise, storage.AlertRaise{
			Rule: rule, HostID: r.host.ID, Hostname: "web <!here>", Subject: s, Severity: "high", Title: "Title of " + s, Detail: "Detail of " + s,
		})
	}
	r.must(r.db.Alerts().Apply(r.Context(), c, r.now))
}

func (r *receiver) resolve(rule *storage.AlertRule, subject string) {
	r.Helper()
	r.must(r.db.Alerts().Apply(r.Context(), storage.AlertChanges{Resolve: []storage.AlertResolve{{RuleID: rule.ID, Subject: subject, Reason: "Fixed."}}}, r.now))
}

func (r *receiver) deliveries() []storage.AlertDelivery {
	r.Helper()
	out, err := r.db.Alerts().AlertDeliveries(r.Context(), r.alerts()[0].ID)
	r.must(err)
	return out
}

func TestWebhookMessages(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.raise(rule, "before") // no webhook yet: never sent
	r.hook(storage.WebhookGeneric, "key", rule)
	if got := r.sent(time.Minute); len(got) != 0 {
		t.Fatalf("sent an alert from before the webhook: %s", got[0].raw)
	}
	r.raise(rule, "a", "b")
	got := r.sent(time.Second)
	if len(got) != 1 {
		t.Fatalf("%d messages, want 1", len(got))
	}
	b := got[0].body
	if b.Event != "alerts" || b.Total != 2 || b.Opened != 2 || len(b.Alerts) != 2 || b.Alerts[0].Event != "opened" || b.Alerts[0].Detail == "" ||
		!strings.HasPrefix(b.Alerts[0].URL, "https://p.example/projects/") || b.Project.ID != r.host.ProjectID {
		t.Fatalf("message %s", got[0].raw)
	}
	h := http.Header{}
	sign(h, "key", r.now, got[0].raw)
	if s := got[0].header.Get(HeaderSignature); s == "" || s != h.Get(HeaderSignature) || got[0].header.Get(HeaderDelivery) != b.DeliveryID {
		t.Fatalf("headers %v", got[0].header)
	}
	// A repeat of an open alert is no news, and what is new waits until
	// 30 seconds have passed.
	r.raise(rule, "a", "c")
	if got := r.sent(10 * time.Second); len(got) != 0 {
		t.Fatalf("sent after 10 seconds: %s", got[0].raw)
	}
	r.raise(rule, "d")
	if got := r.sent(20 * time.Second); len(got) != 1 || got[0].body.Total != 2 {
		t.Fatalf("after 30 seconds: %+v", got)
	}
	if got := r.sent(time.Hour); len(got) != 0 {
		t.Fatalf("sent twice: %s", got[0].raw)
	}
}

// Nobody is told that an alert is over while it may still open again
// without a message.
func TestWebhookResolved(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.hook(storage.WebhookGeneric, "", rule)
	r.raise(rule, "a")
	r.sent(time.Second)
	r.resolve(rule, "a")
	if got := r.sent(59 * time.Minute); len(got) != 0 {
		t.Fatalf("sent within the cooldown: %s", got[0].raw)
	}
	r.raise(rule, "a") // the same alert again
	if got := r.sent(3 * time.Hour); len(got) != 0 {
		t.Fatalf("a reopened alert was sent: %s", got[0].raw)
	}
	r.resolve(rule, "a")
	got := r.sent(time.Hour)
	if len(got) != 1 || got[0].body.Resolved != 1 || got[0].body.Opened != 0 || got[0].body.Alerts[0].ResolvedReason != "Fixed." || got[0].body.Alerts[0].ResolvedAt == nil {
		t.Fatalf("after the cooldown: %+v", got)
	}
	// What was acknowledged is not over, and a rule that is deleted has no
	// cooldown.
	own := NewRule(r.host.ProjectID, KindOf(storage.AlertHostOffline), Params{OfflineMin: 5}, storage.AlertScope{})
	own.Enabled = true
	r.must(r.db.Alerts().CreateRule(t.Context(), &own, nil, 10, "u-scale", r.now))
	r.hook(storage.WebhookGeneric, "", &own)
	r.raise(&own, "h")
	r.sent(time.Minute)
	r.ack(r.alerts(storage.AlertOpen))
	if got := r.sent(2 * time.Hour); len(got) != 0 {
		t.Fatalf("acknowledging was sent: %s", got[0].raw)
	}
	r.must(r.db.Alerts().DeleteRule(t.Context(), own.ID, r.now))
	if got := r.sent(time.Minute); len(got) != 1 || got[0].body.Alerts[0].ResolvedReason != "The rule was deleted." {
		t.Fatalf("after the rule was deleted: %+v", got)
	}
}

func TestWebhookListsFiftyOfMore(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	generic := r.hook(storage.WebhookGeneric, "")
	slack := r.hook(storage.WebhookSlack, "")
	feishu := r.hook(storage.WebhookFeishu, "secret")
	r.must(r.db.Alerts().UpdateRule(t.Context(), rule, &[]string{generic.ID, slack.ID, feishu.ID}, "u-scale", r.now))
	var subjects []string
	for i := range 1200 {
		subjects = append(subjects, fmt.Sprintf("s%04d", i))
	}
	r.raise(rule, subjects...)
	got := r.sent(time.Second)
	if len(got) != 3 {
		t.Fatalf("%d messages, want one per webhook", len(got))
	}
	for _, m := range got {
		text := string(m.raw)
		switch {
		case strings.Contains(text, `"msg_type"`):
			if !strings.Contains(text, "1200 new alerts in") || !strings.Contains(text, "and 1150 more, 1200 in all") || !strings.Contains(text, `"sign"`) ||
				strings.Contains(text, "lark_md") || len(text) > 20_000 {
				t.Errorf("feishu, %d bytes: %.400s", len(text), text)
			}
		case strings.HasPrefix(text, `{"text"`):
			var s struct{ Text string }
			r.must(json.Unmarshal(m.raw, &s))
			if !strings.HasPrefix(s.Text, "1200 new alerts in") || !strings.Contains(s.Text, "and 1150 more, 1200 in all") || strings.Contains(s.Text, "<!here>") {
				t.Errorf("slack: %.400s", s.Text)
			}
		default:
			if m.body.Total != 1200 || len(m.body.Alerts) != maxListed {
				t.Errorf("generic: total %d, listed %d", m.body.Total, len(m.body.Alerts))
			}
		}
	}
	if s := (message{project: &storage.Project{Name: "P"}, total: map[string]int{"opened": 60}, listed: many(50)}).slack("discord.com"); len(s) > 2000 || !strings.Contains(s, "60 in all") {
		t.Errorf("discord, %d bytes: %s", len(s), s)
	}
}

func many(n int) []storage.NoticedAlert {
	out := make([]storage.NoticedAlert, n)
	for i := range out {
		out[i] = storage.NoticedAlert{Event: "opened", Alert: &storage.Alert{Severity: "high", Hostname: "web@everyone", Title: strings.Repeat("t", 80)}}
	}
	return out
}

func TestWebhookRetries(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	hook := r.hook(storage.WebhookGeneric, "", rule)
	repo := r.db.Alerts()
	r.raise(rule, "a")
	r.status = http.StatusServiceUnavailable
	start := r.now
	if got := r.sent(0); len(got) != 1 {
		t.Fatal("not sent")
	}
	if n, err := repo.FailingWebhooks(t.Context(), r.host.ProjectID); err != nil || n != 1 {
		t.Fatalf("failing webhooks = %d, %v", n, err)
	}
	tries := 1
	for r.now.Sub(start) < 24*time.Hour {
		tries += len(r.sent(time.Minute))
	}
	d := r.deliveries()[0]
	if tries != storage.DeliveryAttempts || d.State != storage.DeliveryFailed || d.Attempts != tries || !strings.Contains(d.Error, "503") {
		t.Fatalf("%d tries, %+v", tries, d)
	}
	if took := time.UnixMilli(d.FinishedAt).Sub(start); took < 11*time.Hour || took > 14*time.Hour {
		t.Errorf("gave up after %s, want about 12 hours", took)
	}
	// Every attempt has the id by which a receiver knows it.
	for _, m := range r.got {
		if m.body.DeliveryID != d.ID {
			t.Errorf("delivery id %s, want %s", m.body.DeliveryID, d.ID)
		}
	}

	// Retry sends it again. A refusal is final at once.
	r.status = http.StatusForbidden
	r.must(repo.RetryDelivery(t.Context(), d.ID, r.now))
	if err := repo.RetryDelivery(t.Context(), d.ID, r.now); err == nil {
		t.Error("a pending message was retried")
	}
	if got := r.sent(time.Minute); len(got) != 1 {
		t.Fatal("the retry was not sent")
	}
	if d := r.deliveries()[0]; d.State != storage.DeliveryFailed || d.Attempts != 1 {
		t.Fatalf("after a refusal: %+v", d)
	}

	// News is sent before what failed, whose turn comes once one arrived.
	r.status = http.StatusBadGateway
	r.must(repo.RetryDelivery(t.Context(), d.ID, r.now))
	r.sent(time.Minute)
	r.raise(rule, "b")
	r.status = http.StatusOK
	if got := r.sent(time.Minute); len(got) != 1 || got[0].body.Alerts[0].Title != "Title of b" {
		t.Fatalf("after the outage: %+v", got)
	}
	if got := r.sent(30 * time.Second); len(got) != 1 || got[0].body.Alerts[0].Title != "Title of a" {
		t.Fatalf("the one that failed: %+v", got)
	}
	h, err := repo.Webhook(t.Context(), hook.ID)
	if err != nil || h.LastError != "" || h.LastOKAt != r.now.UnixMilli() || h.LastErrorAt == 0 {
		t.Fatalf("webhook %+v, %v", h, err)
	}
}

// Turning a webhook off gives up what was not sent.
func TestWebhookTurnedOff(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	hook := r.hook(storage.WebhookGeneric, "", rule)
	r.status = http.StatusBadGateway
	r.raise(rule, "a")
	r.sent(time.Second)
	r.raise(rule, "b")
	hook.Enabled = false
	r.must(r.db.Alerts().UpdateWebhook(t.Context(), hook, nil, nil, "u-scale", r.now))
	r.raise(rule, "c")
	hook.Enabled = true
	r.must(r.db.Alerts().UpdateWebhook(t.Context(), hook, nil, nil, "u-scale", r.now))
	r.status = http.StatusOK
	if got := r.sent(24 * time.Hour); len(got) != 0 {
		t.Fatalf("sent after it was off: %s", got[0].raw)
	}
	r.raise(rule, "d")
	if got := r.sent(time.Minute); len(got) != 1 || got[0].body.Total != 1 {
		t.Fatalf("after it was turned on again: %+v", got)
	}
	r.must(r.db.Alerts().DeleteWebhook(t.Context(), hook.ID))
	r.raise(rule, "e")
	r.sent(time.Minute)
}

// Two servers that both think they lead send each message once.
func TestWebhookTwoSenders(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.hook(storage.WebhookGeneric, "", rule)
	other := r.server()
	for i := range 10 {
		r.raise(rule, fmt.Sprint("s", i))
		r.now = r.now.Add(time.Minute)
		var wg sync.WaitGroup
		for _, s := range []*Webhooks{r.sender, other} {
			wg.Go(func() {
				if err := s.Send(t.Context()); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if len(r.got) != i+1 {
			t.Fatalf("round %d: %d messages", i, len(r.got))
		}
	}
}

func TestWebhookTest(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	for _, format := range WebhookFormats {
		h := r.hook(format, "")
		r.answer = ""
		if err := r.sender.Test(t.Context(), h); err != nil {
			t.Errorf("%s: %v", format, err)
		}
		if raw := string(r.got[len(r.got)-1].raw); !strings.Contains(raw, "Test message for") {
			t.Errorf("%s: %s", format, raw)
		}
		if format != storage.WebhookFeishu {
			continue
		}
		// Feishu refuses with HTTP 200.
		r.answer = `{"code":19021,"msg":"private"}`
		if err := r.sender.Test(t.Context(), h); err == nil || !strings.Contains(err.Error(), "signing key") {
			t.Errorf("a wrong signature: %v", err)
		}
	}
	// With another key the stored URL cannot be read.
	h := r.hook(storage.WebhookGeneric, "")
	t.Setenv(cryptobox.EnvVar, strings.Repeat("6b", 32))
	r.sender.logger = slog.New(slog.DiscardHandler)
	if err := r.sender.Test(t.Context(), h); err == nil || !strings.Contains(err.Error(), "enter it again") {
		t.Errorf("with another key: %v", err)
	}
}
