package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// accessLosses are the ways the fixture's user loses access.
var accessLosses = map[string]func(t *testing.T, f *agentRouteFixture){
	"session revoked": func(t *testing.T, f *agentRouteFixture) {
		ctx := context.Background()
		p, _, err := f.RBAC.verifier.Verify(ctx, f.Token, "192.0.2.1")
		if err == nil {
			err = f.DB.AuthTokens().Revoke(ctx, p.TokenID, p.UserID, "test", time.Now())
		}
		if err != nil {
			t.Fatal(err)
		}
	},
	"removed from the project": func(t *testing.T, f *agentRouteFixture) {
		ctx := context.Background()
		other := &user.User{ID: "u-other-admin", Username: "other-admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
		if err := f.DB.Users().Create(ctx, other); err != nil {
			t.Fatal(err)
		}
		if err := f.DB.Users().UpdateRole(ctx, "u-agent-route-admin", user.RoleViewer, nil); err != nil {
			t.Fatal(err)
		}
		_ = f.DB.Projects().RemoveMember(ctx, f.ProjectID, "u-agent-route-admin")
	},
}

// An open terminal closes with its own code, and the shell's stream
// ends, once the user may not use it any more.
func TestTerminalV2_ClosesWhenAccessEnds(t *testing.T) {
	for name, lose := range accessLosses {
		t.Run(name, func(t *testing.T) {
			l := newTerminalOnLink(t, "agent-term-access", 10*time.Millisecond)
			select {
			case <-l.cut:
				t.Fatal("closed while the user has access")
			case <-time.After(100 * time.Millisecond): // several checks
			}
			lose(t, l.fix)
			l.wantClose(t, accessEndedCloseCode, operations.TunnelAccessEnded)
			select {
			case <-l.cut:
			case <-l.ctx.Done():
				t.Error("the shell's stream is still open")
			}
		})
	}
}

// A transfer under way is cut the same way: nothing more reaches the
// host, and its row says why.
func TestTransfer_EndsWhenAccessEnds(t *testing.T) {
	first, ended := make(chan struct{}), make(chan struct{})
	a := setupUploadAgent(t, "agent-up-access", func(_ *v2pb.FileWriteRequest, stream io.ReadWriteCloser) {
		defer close(ended)
		defer func() { _ = stream.Close() }()
		_ = link.WriteFrame(stream, &v2pb.FileWriteResponse{})
		if link.ReadFrame(stream, &v2pb.FileChunk{}) != nil {
			return
		}
		close(first)
		for link.ReadFrame(stream, &v2pb.FileChunk{}) == nil {
		}
	})
	a.fixture.RBAC.accessRecheck = 10 * time.Millisecond
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()

	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	go func() { _, _ = pw.Write(bytes.Repeat([]byte("x"), fileUploadChunkSize)) }() // then nothing
	answered := make(chan struct{})
	var status int
	var answer []byte
	go func() {
		defer close(answered)
		req, _ := http.NewRequest(http.MethodPut, srv.URL+a.fixture.URL("/fs/upload?path=/dst"), pr)
		req.ContentLength = 2 * fileUploadChunkSize
		req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			status = resp.StatusCode
			answer, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
		}
	}()
	select {
	case <-first:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing reached the agent")
	}
	accessLosses["session revoked"](t, a.fixture)
	for what, ch := range map[string]chan struct{}{"the agent's stream": ended, "the request": answered} {
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s goes on", what)
		}
	}
	if want := `"code":"canceled"`; status != http.StatusRequestTimeout || !strings.Contains(string(answer), want) || !strings.Contains(string(answer), "access ended") {
		t.Errorf("answer %d %s, want 408 with %s and the reason", status, answer, want)
	}
	if f := a.recorder.finals; len(f) != 1 || f[0].Status != storage.TransferStatusCanceled || f[0].Error != operations.ErrAccessEnded.Error() {
		t.Errorf("finals = %+v; want one canceled because the access ended", f)
	}
}

// A download whose agent goes on sending is cut too.
func TestDownload_EndsWhenAccessEnds(t *testing.T) {
	a := setupArchiveAgent(t, "agent-down-access", nil, func(_ *v2pb.FileArchiveRequest, stream io.ReadWriteCloser) {
		defer func() { _ = stream.Close() }()
		_ = link.WriteFrame(stream, &v2pb.FileArchiveResponse{})
		for link.WriteFrame(stream, &v2pb.FileChunk{Data: []byte("x")}) == nil {
			time.Sleep(time.Millisecond)
		}
	})
	a.fixture.RBAC.accessRecheck = 10 * time.Millisecond
	gin.SetMode(gin.TestMode)
	r := gin.New()
	a.registerArchiveRoutes(r)
	srv := httptest.NewServer(r)
	defer srv.Close()
	resp := a.authedPost(t, srv.URL, "/fs/archive", map[string]any{"paths": []string{"/d"}, "format": "tar"})
	defer func() { _ = resp.Body.Close() }()
	if _, err := io.ReadFull(resp.Body, make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	accessLosses["removed from the project"](t, a.fixture)
	done := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, resp.Body); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the download goes on")
	}
	if f := a.recorder.waitFinals(t, 1); f[0].Status != storage.TransferStatusCanceled || f[0].Error != operations.ErrAccessEnded.Error() {
		t.Errorf("finals = %+v; want canceled because the access ended", f)
	}
}
