package operations

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Another address asks for the rights to all that the channel tells.
func TestUpdateAlertChannelRepointReauthorizes(t *testing.T) {
	f, _ := alertFixture(t)
	ctx := context.Background()
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)

	admin := f.callers["admin"] // project admin of A: alerts:manage and every read
	ch, err := f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{
		Project: "A", Kind: "slack",
		AlertChannelFields: AlertChannelFields{
			Name:     new("Ops"),
			Events:   &[]string{storage.EventTerminalOpened}, // needs activity:read
			Settings: map[string]string{"url": "https://hooks.example/known"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	repoint := func(c *Caller) error {
		_, err := f.svc.UpdateAlertChannel.Do(ctx, c, &UpdateAlertChannelRequest{
			Project: "A", ID: ch.ID,
			AlertChannelFields: AlertChannelFields{Settings: map[string]string{"url": "https://elsewhere.example/new"}},
		})
		return err
	}

	// A custom role that holds only alerts:manage, a member of A.
	now := time.Now().UTC()
	slug := "alerts-only"
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsGlobal: true, IsProject: true, CreatedAt: now, UpdatedAt: now}, []string{string(authz.AlertsManage)}); err != nil {
		t.Fatal(err)
	}
	u := &user.User{ID: "u-" + slug, Username: slug, PasswordHash: "x", Role: user.Role(slug), CreatedAt: now}
	if err := f.db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(slug)); err != nil {
		t.Fatal(err)
	}
	role := &Caller{UserID: u.ID, Username: slug, Role: user.Role(slug), Origin: OriginREST}
	err = repoint(role)
	if KindOf(err) != apierror.CodeForbidden {
		t.Errorf("custom role with alerts:manage repointed the channel: got %v, want forbidden", err)
	} else if msg := err.Error(); !strings.Contains(msg, "address cannot be changed") || !strings.Contains(msg, string(authz.ActivityRead)) {
		t.Errorf("refusal should name the missing right and that the address cannot change: %q", msg)
	}

	// A token of the admin scoped to alerts:manage only: the owner may read
	// the event, but the token's scope may not.
	tok := *admin
	tok.Token, tok.EnforceScopes, tok.TokenID, tok.Scopes = true, true, "tok-1", []string{string(authz.AlertsManage)}
	tok.Limits = &storage.TokenProjects{All: true}
	if err := repoint(&tok); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("token scoped to alerts:manage repointed the channel: got %v, want forbidden", err)
	}

	// The admin, who may read the event, may still repoint it; and the
	// lesser role may still rename it, which changes no address.
	if err := repoint(admin); err != nil {
		t.Errorf("admin repoint: %v", err)
	}
	if _, err := f.svc.UpdateAlertChannel.Do(ctx, role, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Name: new("Renamed")}}); err != nil {
		t.Errorf("custom role rename without an address change: %v", err)
	}
}

// Events in messages that are not sent yet count too.
func TestUpdateAlertChannelRepointCountsUndeliveredEvents(t *testing.T) {
	f, _ := alertFixture(t)
	ctx := context.Background()
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)

	admin := f.callers["admin"]
	ch, err := f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{
		Project: "A", Kind: "slack",
		AlertChannelFields: AlertChannelFields{
			Name:     new("Ops"),
			Events:   &[]string{storage.EventTerminalOpened}, // needs activity:read
			Settings: map[string]string{"url": "https://hooks.example/known"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// A message of that event that failed and still waits to be retried.
	ms := f.svc.now().UnixMilli()
	if _, err := f.db.ExecContext(ctx, `INSERT INTO alert_deliveries (id, channel_id, state, attempts, next_attempt_at, error, created_at, finished_at)
		VALUES (?, ?, 'failed', 3, 0, 'boom', ?, ?)`, "del-1", ch.ID, ms, ms); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `INSERT INTO event_notices (id, channel_id, event, at, data, due_at, delivery_id)
		VALUES (?, ?, ?, ?, '{}', ?, ?)`, "en-1", ch.ID, storage.EventTerminalOpened, ms, ms, "del-1"); err != nil {
		t.Fatal(err)
	}

	// A custom role with only alerts:manage, a member of A.
	now := time.Now().UTC()
	slug := "alerts-only-undelivered"
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsGlobal: true, IsProject: true, CreatedAt: now, UpdatedAt: now}, []string{string(authz.AlertsManage)}); err != nil {
		t.Fatal(err)
	}
	u := &user.User{ID: "u-" + slug, Username: slug, PasswordHash: "x", Role: user.Role(slug), CreatedAt: now}
	if err := f.db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(slug)); err != nil {
		t.Fatal(err)
	}
	role := &Caller{UserID: u.ID, Username: slug, Role: user.Role(slug), Origin: OriginREST}

	if _, err := f.svc.UpdateAlertChannel.Do(ctx, role, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Events: &[]string{}}}); err != nil {
		t.Fatalf("switch the event off: %v", err)
	}

	_, err = f.svc.UpdateAlertChannel.Do(ctx, role, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Settings: map[string]string{"url": "https://elsewhere.example/new"}}})
	if KindOf(err) != apierror.CodeForbidden {
		t.Errorf("repoint with a failed message of the event: got %v, want forbidden", err)
	} else if msg := err.Error(); !strings.Contains(msg, "address cannot be changed") || !strings.Contains(msg, string(authz.ActivityRead)) {
		t.Errorf("refusal should name the missing right: %q", msg)
	}

	// The admin, who may read the event, may still repoint.
	if _, err := f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Settings: map[string]string{"url": "https://elsewhere.example/ok"}}}); err != nil {
		t.Errorf("admin repoint: %v", err)
	}
}

// manageOnly makes a member of project A whose custom role holds only
// alerts:manage, and returns a caller for it.
func manageOnly(t *testing.T, f *fixture, slug string) *Caller {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := f.db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsGlobal: true, IsProject: true, CreatedAt: now, UpdatedAt: now}, []string{string(authz.AlertsManage)}); err != nil {
		t.Fatal(err)
	}
	u := &user.User{ID: "u-" + slug, Username: slug, PasswordHash: "x", Role: user.Role(slug), CreatedAt: now}
	if err := f.db.Users().Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(slug)); err != nil {
		t.Fatal(err)
	}
	return &Caller{UserID: u.ID, Username: slug, Role: user.Role(slug), Origin: OriginREST}
}

// The web form sends all settings each time; without another value the address is the same.
func TestUpdateAlertChannelRenameKeepsAddress(t *testing.T) {
	f, _ := alertFixture(t)
	ctx := context.Background()
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	f.svc.channels.SMTP = &notify.SMTP{Address: "mail.example:25", From: "alerts@example.com"}

	admin := f.callers["admin"]
	ch, err := f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{
		Project: "A", Kind: "email",
		AlertChannelFields: AlertChannelFields{
			Name:     new("Mail"),
			Events:   &[]string{storage.EventTerminalOpened}, // needs activity:read
			Settings: map[string]string{"recipients": "ops@example.com"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	role := manageOnly(t, f, "alerts-only-rename")

	// Rename, resending the same recipients: the address is unchanged, so it
	// is allowed although the role may not read the event the channel tells.
	if _, err := f.svc.UpdateAlertChannel.Do(ctx, role, &UpdateAlertChannelRequest{
		Project: "A", ID: ch.ID,
		AlertChannelFields: AlertChannelFields{Name: new("Renamed"), Settings: map[string]string{"recipients": "ops@example.com"}},
	}); err != nil {
		t.Errorf("rename resending the same recipients was refused: %v", err)
	}

	// Changing the recipients is a real move, and is refused.
	if _, err := f.svc.UpdateAlertChannel.Do(ctx, role, &UpdateAlertChannelRequest{
		Project: "A", ID: ch.ID,
		AlertChannelFields: AlertChannelFields{Settings: map[string]string{"recipients": "attacker@example.com"}},
	}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("changing the recipients should be refused: got %v, want forbidden", err)
	}
}

// So does a weekly summary that is not sent yet.
func TestUpdateAlertChannelRepointCountsUnsentSummary(t *testing.T) {
	f, _ := alertFixture(t)
	ctx := context.Background()
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)

	admin := f.callers["admin"]
	ch, err := f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{
		Project: "A", Kind: "slack",
		AlertChannelFields: AlertChannelFields{
			Name:     new("Weekly"),
			Settings: map[string]string{"url": "https://hooks.example/known"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ms := f.svc.now().UnixMilli()
	if _, err := f.db.ExecContext(ctx, `INSERT INTO alert_deliveries (id, channel_id, state, attempts, next_attempt_at, error, created_at, finished_at, summary)
		VALUES (?, ?, 'failed', 3, 0, 'boom', ?, ?, '{}')`, "del-s", ch.ID, ms, ms); err != nil {
		t.Fatal(err)
	}

	role := manageOnly(t, f, "alerts-only-summary")

	_, err = f.svc.UpdateAlertChannel.Do(ctx, role, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Settings: map[string]string{"url": "https://elsewhere.example/new"}}})
	if KindOf(err) != apierror.CodeForbidden {
		t.Errorf("repoint with a failed summary: got %v, want forbidden", err)
	} else if msg := err.Error(); !strings.Contains(msg, "weekly_summary") || !strings.Contains(msg, string(authz.HostsRead)) {
		t.Errorf("refusal should name the weekly summary and the missing right: %q", msg)
	}

	// The admin, who may read it, may still repoint.
	if _, err := f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Settings: map[string]string{"url": "https://elsewhere.example/ok"}}}); err != nil {
		t.Errorf("admin repoint: %v", err)
	}
}
