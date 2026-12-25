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

// A channel's host-detail and event switches are checked only as they go
// on. Changing where an existing channel sends re-checks that the caller
// may read everything it is still told of, so a caller with alerts:manage
// but not the matching read cannot point another's channel at an address
// of their own.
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
