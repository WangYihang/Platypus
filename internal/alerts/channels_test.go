package alerts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

func init() {
	if os.Getenv(cryptobox.EnvVar) == "" {
		_ = os.Setenv(cryptobox.EnvVar, strings.Repeat("5a", 32))
	}
}

// receiver is where the channels of a world send to.
type receiver struct {
	*world
	sender *Channels
	url    string

	mu     sync.Mutex
	status int
	answer string
	// retryAfter is the header of that name, "" for none.
	retryAfter string
	got        []request
	arrives    func(path string) // before anything else, for several at once
}

// failOnLog fails the test when the sender logs, which it does for errors
// it does not return.
type failOnLog struct{ t *testing.T }

func (f failOnLog) Write(p []byte) (int, error) {
	f.t.Errorf("logged: %s", p)
	return len(p), nil
}

type request struct {
	path   string
	query  url.Values
	header http.Header
	raw    []byte
	body   jsonBody
}

func newReceiver(w *world) *receiver {
	r := &receiver{world: w, status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if r.arrives != nil {
			r.arrives(req.URL.Path)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		got := request{path: req.URL.Path, query: req.URL.Query(), header: req.Header}
		got.raw, _ = io.ReadAll(req.Body)
		_ = json.Unmarshal(got.raw, &got.body)
		r.got = append(r.got, got)
		if r.retryAfter != "" && r.status != http.StatusOK {
			rw.Header().Set("Retry-After", r.retryAfter)
		}
		rw.WriteHeader(r.status)
		_, _ = rw.Write([]byte(r.answer))
	}))
	w.Cleanup(srv.Close)
	r.url = srv.URL + "/ch"
	r.sender = r.server()
	return r
}

// server is another server's sender on the same database and clock.
func (r *receiver) server() *Channels {
	allowed, err := notify.ParseAllowed([]string{"127.0.0.0/8"})
	r.must(err)
	s := NewChannels(r.db, notify.NewWebhookClient(allowed), "https://p.example/", slog.New(slog.NewTextHandler(failOnLog{r.T}, nil)))
	s.TelegramAPI = strings.TrimSuffix(r.url, "/ch") + "/" // no test reaches the real one
	s.now = func() time.Time { return r.now }
	return s
}

func (r *receiver) ch(kind, key string, rules ...*storage.AlertRule) *storage.AlertChannel {
	r.Helper()
	settings := storage.ChannelSettings{settingURL: r.url}
	for name, required := range channelKinds[kind].settings {
		if required && name != settingURL {
			settings[name] = "x-" + name
		}
	}
	if key != "" {
		settings[settingSigningKey] = key
	}
	h := &storage.AlertChannel{ProjectID: r.host.ProjectID, Name: kind, Kind: kind, Target: "h", Enabled: true}
	r.must(r.db.Alerts().CreateChannel(r.Context(), h, settings, 20, "u-scale", r.now))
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
	r.must(r.db.Alerts().Apply(r.Context(), storage.AlertChanges{Resolve: []storage.AlertResolve{{RuleID: rule.ID, Subject: subject, Reason: sentence.Of("fixed", "Fixed.")}}}, r.now))
}

func (r *receiver) deliveries() []storage.AlertDelivery {
	r.Helper()
	out, _, err := r.db.Alerts().AlertDeliveries(r.Context(), r.alerts()[0].ID, 50)
	r.must(err)
	return out
}

func TestChannelMessages(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.raise(rule, "before") // no channel yet: never sent
	r.ch(ChannelJSON, "key", rule)
	if got := r.sent(time.Minute); len(got) != 0 {
		t.Fatalf("sent an alert from before the channel: %s", got[0].raw)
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

// events is what each message told about its first alert.
func events(got []request) string {
	var out []string
	for _, m := range got {
		out = append(out, m.body.Alerts[0].Event)
	}
	return strings.Join(out, " ")
}

// A receiver never believes that an alert is over while it is open.
func TestChannelResolved(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)
	want := func(d time.Duration, told string) []request {
		t.Helper()
		got := r.sent(d)
		if events(got) != told {
			t.Fatalf("after %s: sent %q, want %q", d, events(got), told)
		}
		return got
	}
	r.raise(rule, "a")
	want(time.Second, "opened")

	// It comes back within 10 minutes: no message.
	r.resolve(rule, "a")
	want(9*time.Minute, "")
	r.raise(rule, "a")
	want(3*time.Hour, "")

	// It stays resolved for 10 minutes, then opens again within the cooldown.
	r.resolve(rule, "a")
	got := want(10*time.Minute, "resolved")
	if a := got[0].body.Alerts[0]; a.ResolvedReason != "Fixed." || a.ResolvedAt == nil || got[0].body.Resolved != 1 {
		t.Fatalf("resolved: %s", got[0].raw)
	}
	r.raise(rule, "a")
	want(time.Minute, "opened")
	r.raise(rule, "a") // still open
	want(time.Minute, "")
	r.resolve(rule, "a")
	want(10*time.Minute, "resolved")
	if n := len(r.alerts()); n != 1 {
		t.Fatalf("%d alerts, want one that opened again", n)
	}
	if d := r.deliveries(); len(d) != 4 || d[0].Event != storage.AlertEventResolved || d[3].Event != storage.AlertEventOpened {
		t.Fatalf("history %+v, want 4, the latest first", d)
	}
	if last, total, err := r.db.Alerts().AlertDeliveries(t.Context(), r.alerts()[0].ID, 1); err != nil || len(last) != 1 || total != 4 {
		t.Fatalf("the last of %d: %+v, %v", total, last, err)
	}

	// Acknowledging sends nothing; deleting the rule ends the alert.
	own := NewRule(r.host.ProjectID, KindOf(storage.AlertHostOffline), Params{OfflineMin: 5}, storage.AlertScope{})
	own.Enabled = true
	r.must(r.db.Alerts().CreateRule(t.Context(), &own, nil, 20, "u-scale", r.now))
	r.ch(ChannelJSON, "", &own)
	r.raise(&own, "h")
	want(time.Minute, "opened")
	r.ack(r.alerts(storage.AlertOpen))
	want(2*time.Hour, "")
	r.must(r.db.Alerts().DeleteRule(t.Context(), own.ID, r.now))
	if got := want(10*time.Minute, "resolved"); got[0].body.Alerts[0].ResolvedReason != "The rule was deleted." {
		t.Fatalf("after the rule was deleted: %s", got[0].raw)
	}
}

// Messages that are tried again after an outage of the receiver do not
// contradict the news that came before them.
func TestChannelLateMessages(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)

	// "resolved" may have arrived or not when the alert opens again.
	r.raise(rule, "a")
	r.sent(time.Second)
	r.resolve(rule, "a")
	r.status = http.StatusBadGateway
	if got := r.sent(10 * time.Minute); events(got) != "resolved" {
		t.Fatalf("sent %q", events(got))
	}
	r.raise(rule, "a")
	r.status = http.StatusOK
	var got []request
	for range 24 * 60 {
		got = append(got, r.sent(time.Minute)...)
	}
	if events(got) != "opened" {
		t.Fatalf("after the outage: %q, want opened alone", events(got))
	}

	// "opened" that arrives after "resolved" says that it is over.
	r.status = http.StatusBadGateway
	r.raise(rule, "b")
	for range 8 {
		r.sent(time.Minute)
	}
	r.resolve(rule, "b")
	r.sent(time.Minute)
	r.status = http.StatusOK
	got = nil
	for range 60 {
		got = append(got, r.sent(time.Minute)...)
	}
	if events(got) != "resolved opened" && events(got) != "opened resolved" {
		t.Fatalf("after the second outage: %q", events(got))
	}
	for _, m := range got {
		if m.body.Alerts[0].ResolvedAt == nil {
			t.Errorf("does not say that it is over: %s", m.raw)
		}
	}
	late := storage.NoticedAlert{Event: storage.AlertEventOpened, Alert: &storage.Alert{State: storage.AlertResolved, FinishedAt: r.now.UnixMilli()}}
	if line := (message{clock: message{}.newClock()}).alertLine(late, false); !strings.Contains(line, "It is over since ") {
		t.Errorf("line %q", line)
	}
}

// A channel that was added to a rule hears of an alert that opens again.
func TestChannelAddedBeforeReopening(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.raise(rule, "a")
	r.ch(ChannelJSON, "", rule)
	r.resolve(rule, "a")
	if got := r.sent(20 * time.Minute); len(got) != 0 {
		t.Fatalf("told the end of an alert it never heard of: %s", got[0].raw)
	}
	r.raise(rule, "a")
	if got := r.sent(time.Minute); events(got) != "opened" {
		t.Fatalf("sent %q", events(got))
	}
}

// With another server key the stored settings are lost: a change must
// bring all of them, or a signing key would vanish unnoticed.
func TestChannelSettingsWithAnotherKey(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	ch := r.ch(ChannelJSON, "key")
	repo := r.db.Alerts()
	change := func(s storage.ChannelSettings) error {
		return repo.UpdateChannel(t.Context(), ch, s, "u-scale", r.now, nil)
	}
	r.must(change(storage.ChannelSettings{settingURL: "https://new.example"}))
	if s, err := repo.ChannelSettings(t.Context(), ch.ID); err != nil || s[settingURL] != "https://new.example" || s[settingSigningKey] != "key" {
		t.Fatalf("settings %v, %v", s, err)
	}
	t.Setenv(cryptobox.EnvVar, strings.Repeat("6b", 32))
	if err := change(storage.ChannelSettings{settingURL: r.url}); !errors.Is(err, storage.ErrChannelSettings) {
		t.Fatalf("changed the URL alone: %v", err)
	}
	r.must(change(nil)) // a new name needs no settings
	r.must(change(storage.ChannelSettings{settingURL: r.url, settingSigningKey: ""}))
	if s, err := repo.ChannelSettings(t.Context(), ch.ID); err != nil || len(s) != 1 || s[settingURL] != r.url {
		t.Fatalf("settings %v, %v", s, err)
	}
}

func TestChannelListsFiftyOfMore(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	generic := r.ch(ChannelJSON, "")
	slack := r.ch(ChannelSlack, "")
	feishu := r.ch(ChannelFeishu, "secret")
	r.must(r.db.Alerts().UpdateRule(t.Context(), rule, &[]string{generic.ID, slack.ID, feishu.ID}, "u-scale", r.now))
	var subjects []string
	for i := range 1200 {
		subjects = append(subjects, fmt.Sprintf("s%04d", i))
	}
	r.raise(rule, subjects...)
	got := r.sent(time.Second)
	if len(got) != 3 {
		t.Fatalf("%d messages, want one per channel", len(got))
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

func TestChannelRetries(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	ch := r.ch(ChannelJSON, "", rule)
	repo := r.db.Alerts()
	r.raise(rule, "a")
	r.status = http.StatusServiceUnavailable
	start := r.now
	if got := r.sent(0); len(got) != 1 {
		t.Fatal("not sent")
	}
	if n, err := repo.FailingChannels(t.Context(), r.host.ProjectID); err != nil || n != 1 {
		t.Fatalf("failing channels = %d, %v", n, err)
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
	h, err := repo.Channel(t.Context(), ch.ID)
	if err != nil || h.LastError != "" || h.LastOKAt != r.now.UnixMilli() || h.LastErrorAt == 0 {
		t.Fatalf("channel %+v, %v", h, err)
	}
}

// Turning a channel off gives up what was not sent.
func TestChannelTurnedOff(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	ch := r.ch(ChannelJSON, "", rule)
	r.status = http.StatusBadGateway
	r.raise(rule, "a")
	r.sent(time.Second)
	r.raise(rule, "b")
	ch.Enabled = false
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, nil, "u-scale", r.now, nil))
	r.raise(rule, "c")
	ch.Enabled = true
	r.must(r.db.Alerts().UpdateChannel(t.Context(), ch, nil, "u-scale", r.now, nil))
	r.status = http.StatusOK
	if got := r.sent(24 * time.Hour); len(got) != 0 {
		t.Fatalf("sent after it was off: %s", got[0].raw)
	}
	r.raise(rule, "d")
	if got := r.sent(time.Minute); len(got) != 1 || got[0].body.Total != 1 {
		t.Fatalf("after it was turned on again: %+v", got)
	}
	r.must(r.db.Alerts().DeleteChannel(t.Context(), ch.ID, nil, r.now))
	r.raise(rule, "e")
	r.sent(time.Minute)
}

// Two servers that both think they lead send each message once.
func TestChannelTwoSenders(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	rule := r.rule(storage.AlertFindingNew)
	r.ch(ChannelJSON, "", rule)
	other := r.server()
	for i := range 10 {
		r.raise(rule, fmt.Sprint("s", i))
		r.now = r.now.Add(time.Minute)
		var wg sync.WaitGroup
		for _, s := range []*Channels{r.sender, other} {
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

func TestChannelLanguage(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	r.answer = "ok"
	for kind, want := range map[string]string{ChannelSlack: "测试消息", ChannelJSON: "Test message:"} {
		h := r.ch(kind, "")
		h.Language = translate.Chinese
		r.must(r.sender.Test(t.Context(), h, Tester{}))
		if raw := string(r.got[len(r.got)-1].raw); !strings.Contains(raw, want) {
			t.Errorf("%s: %s", kind, raw)
		}
	}
}

func TestChannelTest(t *testing.T) {
	r := newReceiver(newWorld(t, 1))
	for _, kind := range ChannelKinds() {
		if kind == ChannelEmail { // TestEmailTest
			continue
		}
		r.answer = `{"errcode":0,"errmsg":"ok"}`
		if kind == ChannelFeishu {
			r.answer = ""
		}
		h := r.ch(kind, "")
		if kind == ChannelTelegram {
			h = r.telegram()
		}
		if err := r.sender.Test(t.Context(), h, Tester{}); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		if raw := string(r.got[len(r.got)-1].raw); !strings.Contains(raw, "Test message:") {
			t.Errorf("%s: %s", kind, raw)
		}
		if kind != ChannelFeishu {
			continue
		}
		// Feishu refuses with HTTP 200.
		r.answer = `{"code":19021,"msg":"private"}`
		if err := r.sender.Test(t.Context(), h, Tester{}); err == nil || !strings.Contains(err.Error(), "signing key") {
			t.Errorf("a wrong signature: %v", err)
		}
	}
	// With another key the stored URL cannot be read.
	h := r.ch(ChannelJSON, "")
	t.Setenv(cryptobox.EnvVar, strings.Repeat("6b", 32))
	r.sender.logger = slog.New(slog.DiscardHandler)
	if err := r.sender.Test(t.Context(), h, Tester{}); err == nil || !strings.Contains(err.Error(), "enter them again") {
		t.Errorf("with another key: %v", err)
	}
}
