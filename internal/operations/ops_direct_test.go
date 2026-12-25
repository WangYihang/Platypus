package operations

import (
	"io"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Files go directly only with the switches of the server and the project, and
// an agent that can do it.
func TestDirectPolicy(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := t.Context()
	reg := settings.New(f.db, nil)
	f.svc = New(Deps{DB: f.db, Settings: reg})
	host := *f.hostA
	allowed := func(what string, want bool) {
		t.Helper()
		if err := NewDirectFiles(f.db, reg).Allowed(ctx, &host); (err == nil) != want {
			t.Errorf("%s: %v", what, err)
		}
	}
	set := func(who string, on *bool) error {
		_, err := f.svc.SetDirectPolicy.Do(ctx, f.callers[who], &SetDirectPolicyRequest{Project: "A", Enabled: on})
		return err
	}
	yes, no := true, false

	host.AgentSupport = &plugincompat.Advertisement{Features: []string{plugincompat.FeatureDirect}}
	allowed("both switches off", false)
	if err := set("operator", &yes); !Refused(err) {
		t.Errorf("an operator switched it on: %v", err)
	}
	if err := set("admin", nil); err == nil {
		t.Error("a request without enabled was accepted")
	}
	if err := set("admin", &yes); err != nil {
		t.Fatal(err)
	}
	allowed("only the project's on", false)
	if err := reg.Set(ctx, settings.KeyDirectEnabled, "true", "u-global-admin"); err != nil {
		t.Fatal(err)
	}
	allowed("both on", true)
	if p, err := f.svc.GetDirectPolicy.Do(ctx, f.callers["viewer"], &ProjectRequest{Project: "A"}); err != nil || *p != (DirectPolicy{ServerEnabled: true, Enabled: true}) {
		t.Errorf("%+v, %v", p, err)
	}
	host.AgentSupport = nil
	allowed("an agent that cannot", false)
	host.AgentSupport = &plugincompat.Advertisement{Features: []string{plugincompat.FeatureDirect}}
	if err := set("admin", &no); err != nil {
		t.Fatal(err)
	}
	allowed("only the server's on", false)
}

// A dropped file belongs to the same user of the host when it goes directly.
func TestDirectUploadOfADroppedFile(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	asked := make(chan *v2pb.DirectRequest, 1)
	sess := fakeStreamSession(t, func(hdr *v2pb.StreamHeader, s io.ReadWriteCloser) {
		defer func() { _ = s.Close() }()
		req := &v2pb.DirectRequest{}
		if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_DIRECT && proto.Unmarshal(hdr.GetMetadata(), req) == nil {
			asked <- req
		}
	})
	files := &HostFiles{Host: f.hostA, sess: sess, as: authz.AsAgent(), allowed: map[v2pb.StreamType]bool{v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD: true}}
	uploads := NewFileUploads(f.db, nil, nil, nil)
	for _, c := range []struct {
		dropped  storage.Dropped
		user     string
		signedIn bool
	}{
		{storage.Dropped{}, "", false},
		{storage.Dropped{Origin: storage.OriginTerminal, HostUser: "anna", HostUserKind: storage.HostUserSwitch}, "anna", false},
		{storage.Dropped{Origin: storage.OriginDesktop, HostUser: `PC\anna`, HostUserKind: storage.HostUserSignedIn}, `PC\anna`, true},
	} {
		id := "upload-" + c.dropped.HostUserKind + c.dropped.Origin
		ft := &storage.FileTransfer{
			ID: id, ProjectID: "A", HostID: f.hostA.ID, UserID: f.callers["admin"].UserID, Direction: storage.TransferDirectionUpload,
			Kind: storage.TransferKindFile, PathsJSON: TransferPath("/f"), Status: storage.TransferStatusRunning, StartedAt: time.Now(), Dropped: c.dropped,
		}
		if err := f.db.FileUploads().Create(t.Context(), ft, &storage.FileUpload{PartSize: 1, Keep: time.Hour}, 9, time.Now()); err != nil {
			t.Fatal(err)
		}
		as, path, err := uploads.ToTakeParts(t.Context(), files, ft.UserID, id)
		if err != nil || path != "/f" {
			t.Fatalf("%q, %v", path, err)
		}
		s, err := as.OpenDirect(t.Context(), &v2pb.DirectRequest{Allowed: &v2pb.DirectRequest_UploadId{UploadId: id}}, "")
		if err != nil {
			t.Fatal(err)
		}
		if req := <-asked; req.GetUser() != c.user || req.GetSignedIn() != c.signedIn {
			t.Errorf("%+v goes as %q, signed in %v", c.dropped, req.GetUser(), req.GetSignedIn())
		}
		_ = s.Close()
	}
}
