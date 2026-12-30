package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestProtections(t *testing.T) {
	r, db, reg := adminSettingsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	want := func(when, body string) {
		t.Helper()
		if w := probeReqWithPath(r, "GET", "/api/v1/admin/protections", tok, nil); w.Code != http.StatusOK || w.Body.String() != body {
			t.Errorf("%s: %d %s\nwant %s", when, w.Code, w.Body.String(), body)
		}
	}
	want("new", `{"second_factor":"nobody","min_password_length":12,"unknown_publishers":false,"account_messages":false,"key_with_data":false,"host_approval":true}`)

	channel := &storage.AlertChannel{Name: "ops", Kind: "webhook", Enabled: false, Events: []string{storage.AccountEvents[0]}}
	if err := db.Alerts().CreateChannel(t.Context(), channel, storage.ChannelSettings{"url": "https://x.example"}, 20, admin.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		settings.KeyAuthRequireSecondFactor: `"everybody"`, settings.KeyAuthMinPasswordLength: "8",
		settings.KeyPluginsAllowUnknownPublishers: "true", settings.KeyEnrollmentRequireApproval: "false",
	} {
		if err := reg.Set(t.Context(), key, value, admin.ID); err != nil {
			t.Fatal(err)
		}
	}
	want("changed, and the channel is off", `{"second_factor":"everybody","min_password_length":8,"unknown_publishers":true,"account_messages":false,"key_with_data":false,"host_approval":false}`)

	channel.Enabled = true
	if err := db.Alerts().UpdateChannel(t.Context(), channel, nil, admin.ID, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	want("the channel is on", `{"second_factor":"everybody","min_password_length":8,"unknown_publishers":true,"account_messages":true,"key_with_data":false,"host_approval":false}`)
}

func TestProtectionsAreForAdministrators(t *testing.T) {
	r, db, _ := adminSettingsTestSetup(t)
	u := seedUserForAPITest(t, db, "bob", user.RoleOperator)
	tok := mintBearerForUserID(t, db, u.ID, user.RoleOperator)
	for _, path := range []string{"/api/v1/admin/protections", "/api/v1/admin/old-recordings?days=30"} {
		wantStatus(t, probeReqWithPath(r, "GET", path, tok, nil), http.StatusForbidden)
		wantStatus(t, probeReqWithPath(r, "GET", path, "", nil), http.StatusUnauthorized)
	}
}

// It counts what the setting would delete: not a recording that still goes on.
func TestOldRecordings(t *testing.T) {
	r, db, _ := adminSettingsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	project := &storage.Project{ID: "p1", Slug: "p1", Name: "P1", CreatedBy: admin.ID}
	if err := db.Projects().Create(t.Context(), project); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for id, days := range map[string]int{"r1": 1, "r40": 40, "r100": 100, "open100": 100} {
		rec := &storage.TerminalRecording{ID: id, ProjectID: project.ID, FilePath: id, Status: storage.RecordingStatusRecording, StartedAt: now.AddDate(0, 0, -days)}
		if err := db.TerminalRecordings().Create(t.Context(), rec); err != nil {
			t.Fatal(err)
		}
		if id == "open100" {
			continue
		}
		if err := db.TerminalRecordings().Finish(t.Context(), id, storage.RecordingStatusCompleted, 1, 1, 1, "", now); err != nil {
			t.Fatal(err)
		}
	}
	for days, want := range map[string]string{"30": `{"count":2}`, "90": `{"count":1}`, "365": `{"count":0}`} {
		if w := probeReqWithPath(r, "GET", "/api/v1/admin/old-recordings?days="+days, tok, nil); w.Body.String() != want {
			t.Errorf("%s days: %d %s, want %s", days, w.Code, w.Body.String(), want)
		}
	}
	for _, query := range []string{"", "?days=0", "?days=-1", "?days=x", "?days=99999999999"} {
		wantStatus(t, probeReqWithPath(r, "GET", "/api/v1/admin/old-recordings"+query, tok, nil), http.StatusBadRequest)
	}
}
