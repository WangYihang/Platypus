package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/direct"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// directEnv has one host, whose agent is the real one but for reading: it
// serves content for every path.
type directEnv struct {
	*agentRouteFixture
	t       *testing.T
	srv     *httptest.Server
	rec     *activity.Recorder
	cancels *TransferCancelRegistry
	links   *core.AgentLinkService
	content []byte
	dir     string
	read    atomic.Pointer[v2pb.FileReadRequest] // the last one
	// more lets a read of the server go on after its first frames.
	more chan struct{}
}

func newDirectEnv(t *testing.T) *directEnv {
	t.Helper()
	e := &directEnv{agentRouteFixture: newAgentRouteFixture(t, "agent-direct"), t: t, dir: t.TempDir(),
		cancels: NewTransferCancelRegistry(), content: uploadData(3 << 20), more: make(chan struct{})}
	ctx := context.Background()
	adv := &plugincompat.Advertisement{Features: []string{plugincompat.FeatureDirect, plugincompat.FeatureFileReadStops, plugincompat.FeatureFileUploadParts}}
	reg := settings.New(e.DB, nil)
	err := errors.Join(e.DB.Hosts().SetAgentSupport(ctx, e.AgentID, adv),
		reg.Set(ctx, settings.KeyDirectEnabled, "true", "u-agent-route-admin"),
		e.DB.Projects().SetDirectEnabled(ctx, e.ProjectID, true))
	if err != nil {
		t.Fatal(err)
	}

	e.rec = activity.New(e.DB)
	activity.SetRecorder(e.rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	audit, links := operations.NewTransferAudit(e.rec), core.NewAgentLinkService()
	e.links = links
	e.RBAC.accessRecheck = 50 * time.Millisecond
	e.srv = tlsServer(t, true, func(r *gin.Engine) {
		RegisterV2FileArchiveRoutes(r, FileArchiveDeps{
			Service: links, RBAC: e.RBAC, Recorder: NewDBTransferRecorder(e.DB), Cancels: e.cancels, Activity: audit,
			Uploads: operations.NewFileUploads(e.DB, links, &testUploadPolicy{keep: time.Hour}, audit),
			Direct:  operations.NewDirectFiles(e.DB, reg),
		})
		RegisterV1TransferRoutes(r, TransferRoutesDeps{DB: e.DB, RBAC: e.RBAC, Cancels: e.cancels})
	})

	sc, ac := net.Pipe()
	server, err := link.NewClientSession(sc)
	if err != nil {
		t.Fatal(err)
	}
	host, err := link.NewServerSession(ac)
	if err != nil {
		t.Fatal(err)
	}
	links.Register(e.AgentID, server)
	served, plugins := make(chan struct{}), writePlugin(t)
	go func() {
		defer close(served)
		_ = agent.ServeLink(ctx, host, agent.AgentHandlerDeps{Direct: "127.0.0.1:1", PluginStream: func(ctx context.Context, typ v2pb.StreamType, s io.ReadWriteCloser, meta []byte) (bool, error) {
			switch typ {
			case v2pb.StreamType_STREAM_TYPE_RPC:
				a := &archiveTestAgent{}
				a.mtime.Store(1_700_000_000_000_000_000)
				a.answerStat(s)
			case v2pb.StreamType_STREAM_TYPE_FILE_READ:
				defer func() { _ = s.Close() }()
				return true, e.serveRead(ctx, s, meta)
			default:
				return plugins.DispatchStream(ctx, typ, s, meta)
			}
			return true, nil
		}})
	}()
	t.Cleanup(func() { _ = server.Close(); _ = host.Close(); <-served })
	return e
}

// serveRead sends all of the file directly. Through the server it stops after
// a little, until e.more is closed.
func (e *directEnv) serveRead(ctx context.Context, s io.ReadWriteCloser, meta []byte) error {
	req := &v2pb.FileReadRequest{}
	if err := proto.Unmarshal(meta, req); err != nil {
		return err
	}
	e.read.Store(req)
	limit := int64(2 * readFrame)
	if req.GetLength() == 0 { // the server asks for pieces
		limit = 1 << 40
	}
	if err := sendFile(s, req, e.content, limit); err != nil || limit > 1<<30 {
		return err
	}
	gone := make(chan struct{})
	go func() { _, _ = s.Read(make([]byte, 1)); close(gone) }()
	select {
	case <-e.more:
	case <-gone:
	case <-ctx.Done():
	}
	return nil
}

func (e *directEnv) do(ctx context.Context, token, method, suffix string, body io.Reader, hdr ...string) *http.Response {
	e.t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, e.srv.URL+e.URL(suffix), body)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	for i := 0; i < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

// introduced is what a client has once the server let it connect.
type introduced struct {
	conn  *direct.Conn
	lines *json.Decoder
	leave context.CancelFunc
}

func (e *directEnv) connect(suffix string) *introduced {
	e.t.Helper()
	end, err := direct.New()
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(end.Close)
	me := directRequestJSON{Key: end.Key()}
	me.Seen, me.Own = end.Addresses(e.t.Context(), nil).Strings()
	if len(me.Own) == 0 {
		e.t.Skip("this machine has no address but loopback")
	}
	b, _ := json.Marshal(me)
	ctx, leave := context.WithCancel(e.t.Context())
	e.t.Cleanup(leave)
	res := e.do(ctx, e.Token, http.MethodPost, suffix, bytes.NewReader(b), "Content-Type", "application/json")
	i := &introduced{lines: json.NewDecoder(res.Body), leave: leave}
	var a directAnswerJSON
	if err := i.lines.Decode(&a); err != nil || res.StatusCode != http.StatusOK {
		e.t.Fatalf("%s, %v", res.Status, err)
	}
	m := direct.Meeting{Secret: a.Secret, Key: a.Key}
	if m.Peer, err = direct.ParseAddresses(a.Seen, a.Own); err != nil {
		e.t.Fatal(err)
	}
	wait, stop := context.WithTimeout(e.t.Context(), direct.Patience)
	defer stop()
	if i.conn, err = end.Connect(wait, direct.Client, m); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { i.conn.Close(false) })
	return i
}

// ended is the last line of the server.
func (i *introduced) ended(t *testing.T) string {
	t.Helper()
	for {
		var a directAnswerJSON
		if err := i.lines.Decode(&a); err != nil {
			t.Fatal(err)
		}
		if a.Ended != "" {
			return a.Ended
		}
	}
}

// download begins one through the server, which stops after the first frames.
func (e *directEnv) download() (id string, leave context.CancelFunc) {
	e.t.Helper()
	ctx, leave := context.WithCancel(e.t.Context())
	e.t.Cleanup(leave)
	res := e.do(ctx, e.Token, http.MethodGet, "/fs/read?path=/f", nil, directHeader, "1")
	if _, err := io.ReadFull(res.Body, make([]byte, readFrame)); err != nil {
		e.t.Fatal(err)
	}
	if offer := res.Header.Get(directHeader); offer != directNoSTUN {
		e.t.Fatalf("offer %q", offer)
	}
	return res.Header.Get(transferIDHeader), leave
}

// handedOver waits until the download runs on its direct connection.
func (e *directEnv) handedOver(id string) {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !e.cancels.Runs(id); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatal("the direct connection did not take the download over")
		}
	}
}

func (e *directEnv) wait(id, status string) *storage.FileTransfer {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		ft, err := e.DB.FileTransfers().Get(context.Background(), id)
		if err == nil && ft.Status == status {
			return ft
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("transfer = %+v, %v; want it %s", ft, err, status)
		}
	}
}

// readFrom reads the file from the byte at on.
func (i *introduced) readFrom(t *testing.T, at int64) []byte {
	t.Helper()
	s, err := i.conn.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	var head v2pb.FileReadResponse
	if err := errors.Join(link.WriteFrame(s, &v2pb.DirectOpen{Offset: at}), link.ReadFrame(s, &head)); err != nil || head.GetError() != "" {
		t.Fatal(err, head.GetError())
	}
	var got []byte
	for {
		var c v2pb.FileChunk
		if err := link.ReadFrame(s, &c); err != nil {
			t.Fatalf("after %d bytes: %v", len(got), err)
		}
		if got = append(got, c.GetData()...); c.GetEof() {
			return got
		}
	}
}

// The client leaves the server's way for the direct one; the transfer is one,
// and done.
func TestDirectDownload(t *testing.T) {
	e := newDirectEnv(t)
	id, leave := e.download()
	i := e.connect("/fs/read/direct?path=/f&transfer=" + id)
	leave()
	if got := i.readFrom(t, 1000); !bytes.Equal(got, e.content[1000:]) {
		t.Errorf("%d other bytes", len(got))
	}
	if r := e.read.Load(); r.GetPath() != "/f" || r.GetOffset() != 1000 {
		t.Errorf("the agent was asked for %v", r)
	}
	i.conn.Close(true)
	if why := i.ended(t); why != "done" {
		t.Errorf("ended: %s", why)
	}
	if ft := e.wait(id, storage.TransferStatusDone); ft.BytesTransferred != int64(len(e.content)) {
		t.Errorf("%d bytes", ft.BytesTransferred)
	}
	e.rec.Close()
	rows, _, err := e.DB.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{ProjectID: &e.ProjectID, Categories: []string{storage.CategoryFile}})
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]int{}
	for _, r := range rows {
		said[r.Action]++
	}
	if said["file.direct"] != 1 || said["download.file"] != 1 {
		t.Errorf("activities: %v", said)
	}
}

// Without the direct connection the download is what it was: canceled.
func TestDirectDownloadBreaks(t *testing.T) {
	e := newDirectEnv(t)
	for name, c := range map[string]struct {
		end    func(i *introduced, id string)
		status string
	}{
		"the client is gone": {func(i *introduced, _ string) { i.leave() }, storage.TransferStatusCanceled},
		"canceled in the list": {func(_ *introduced, id string) {
			if !e.cancels.Cancel(id) {
				t.Error("nothing to cancel")
			}
		}, storage.TransferStatusCanceled},
		"the connection broke": {func(i *introduced, _ string) { i.conn.Close(false) }, storage.TransferStatusFailed},
	} {
		t.Run(name, func(t *testing.T) {
			id, leave := e.download()
			i := e.connect("/fs/read/direct?path=/f&transfer=" + id)
			leave()
			i.readFrom(t, 0)
			e.handedOver(id)
			for ft := e.wait(id, storage.TransferStatusRunning); ft.BytesTransferred < int64(len(e.content)); ft = e.wait(id, storage.TransferStatusRunning) {
				time.Sleep(5 * time.Millisecond) // until the row is the connection's
			}
			c.end(i, id)
			e.wait(id, c.status)
			select {
			case <-i.conn.Context().Done():
			case <-time.After(10 * time.Second):
				t.Error("the connection goes on")
			}
		})
	}
}

// A server that stops says so, and leaves the download in a state to go on from.
func TestDirectDownloadWhenTheServerStops(t *testing.T) {
	e := newDirectEnv(t)
	id, leave := e.download()
	i := e.connect("/fs/read/direct?path=/f&transfer=" + id)
	leave()
	i.readFrom(t, 0)
	e.handedOver(id)
	sess, _, _ := e.links.GetLocal(e.AgentID)
	sess.BeginMove()
	_ = sess.Close()
	if why := i.ended(t); why != drain.MovedMessage {
		t.Errorf("the client hears %q", why)
	}
	if ft := e.wait(id, storage.TransferStatusFailed); ft.ErrorMessage != drain.MovedMessage {
		t.Errorf("recorded: %q", ft.ErrorMessage)
	}
}

func TestDirectUpload(t *testing.T) {
	e := newDirectEnv(t)
	data := e.content
	begin := func(name string) operations.UploadStatus {
		b, _ := json.Marshal(map[string]any{"path": filepath.Join(e.dir, name), "size": len(data), "file_name": name})
		res := e.do(t.Context(), e.Token, http.MethodPost, "/fs/uploads", bytes.NewReader(b), directHeader, "1")
		var st operations.UploadStatus
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil || res.Header.Get(directHeader) == "" {
			t.Fatal(res.Status, res.Header, err)
		}
		return st
	}
	arrived := func(st operations.UploadStatus, of []byte) int {
		sum := sha256.Sum256(of)
		return e.do(t.Context(), e.Token, http.MethodPut, partURL(st), nil, directPartHeader, "1",
			"Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":").StatusCode
	}
	finish := func(id string) operations.UploadStatus {
		if res := e.do(t.Context(), e.Token, http.MethodPost, "/fs/uploads/"+id+"/finish", strings.NewReader("{}")); res.StatusCode != http.StatusAccepted {
			t.Fatal(res.Status)
		}
		for {
			var st operations.UploadStatus
			if err := json.NewDecoder(e.do(t.Context(), e.Token, http.MethodGet, "/fs/uploads/"+id, nil).Body).Decode(&st); err != nil {
				t.Fatal(err)
			}
			if st.State != storage.UploadFinishing {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	send := func(st operations.UploadStatus, probe bool, what []byte) error {
		s, err := e.connect("/fs/uploads/" + st.TransferID + "/direct").conn.OpenStream()
		if err != nil {
			t.Fatal(err)
		}
		var r v2pb.FileUploadReply
		for err = link.WriteFrame(s, &v2pb.DirectOpen{Probe: probe}); err == nil && len(what) > 0; {
			n := min(len(what), 64<<10)
			err = link.WriteFrame(s, &v2pb.FileChunk{Data: what[:n], Eof: n == len(what)})
			what = what[n:]
		}
		_ = s.Close()
		if err = errors.Join(err, link.ReadFrame(s, &r)); err == nil && r.GetReceivedBytes() != int64(len(data)) {
			t.Errorf("the host has %d bytes: %s", r.GetReceivedBytes(), r.GetMessage())
		}
		return err
	}

	good := begin("good")
	if err := send(good, true, data); !errors.Is(err, io.EOF) {
		t.Errorf("a probe: %v", err)
	}
	if err := send(good, false, data); err != nil {
		t.Fatal(err)
	}
	if code := arrived(good, data); code != http.StatusOK {
		t.Fatalf("part: %d", code)
	}
	if st := finish(good.TransferID); st.Status != storage.TransferStatusDone {
		t.Errorf("ended as %+v", st)
	}
	if b, err := os.ReadFile(filepath.Join(e.dir, "good")); err != nil || !bytes.Equal(b, data) {
		t.Errorf("%d bytes, %v", len(b), err)
	}

	// A client that says that something else arrived gains nothing.
	bad := begin("bad")
	if err := send(bad, false, data); err != nil {
		t.Fatal(err)
	}
	if code := arrived(bad, data[1:]); code != http.StatusOK {
		t.Fatalf("part: %d", code)
	}
	if st := finish(bad.TransferID); st.Status != storage.TransferStatusFailed {
		t.Errorf("ended as %+v", st)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "bad")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is there: %v", err)
	}
}

// It ends with the access, whatever the client does.
func TestDirectEndsWithAccess(t *testing.T) {
	for what, lose := range accessLosses {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			e := newDirectEnv(t)
			id, _ := e.download()
			i := e.connect("/fs/read/direct?path=/f&transfer=" + id)
			lose(t, e.agentRouteFixture)
			select {
			case <-i.conn.Context().Done():
			case <-time.After(10 * time.Second):
				t.Error("the connection goes on")
			}
		})
	}
}

func TestDirectRefused(t *testing.T) {
	e := newDirectEnv(t)
	id, _ := e.download()
	key := `{"key":"` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `"}`
	ask := func(token, path, id, body string) (int, string) {
		res := e.do(t.Context(), token, http.MethodPost, "/fs/read/direct?path="+url.QueryEscape(path)+"&transfer="+id, strings.NewReader(body))
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	other := mintSessionForTest(t, e.DB, seedUserForAPITest(t, e.DB, "somebody-else", user.RoleAdmin))
	for name, c := range map[string]struct {
		token, path, id, body string
		want                  int
	}{
		"another file":            {e.Token, "/etc/shadow", id, key, http.StatusNotFound},
		"somebody else":           {other, "/f", id, key, http.StatusNotFound},
		"no such download":        {e.Token, "/f", "nope", key, http.StatusNotFound},
		"an address of loopback":  {e.Token, "/f", id, `{"own":["127.0.0.1:2000"]}`, http.StatusBadRequest},
		"a port of the system":    {e.Token, "/f", id, `{"seen":["203.0.113.5:53"]}`, http.StatusBadRequest},
		"something that is no IP": {e.Token, "/f", id, `{"seen":["example.com:2000"]}`, http.StatusBadRequest},
	} {
		if code, body := ask(c.token, c.path, c.id, c.body); code != c.want {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}

	if err := e.DB.Projects().SetDirectEnabled(t.Context(), e.ProjectID, false); err != nil {
		t.Fatal(err)
	}
	if code, body := ask(e.Token, "/f", id, key); code != http.StatusConflict {
		t.Errorf("switched off: %d %s", code, body)
	}
	res := e.do(t.Context(), e.Token, http.MethodGet, "/fs/read?path=/f", nil, directHeader, "1")
	if offer := res.Header.Get(directHeader); offer != "" {
		t.Errorf("offered while switched off: %q", offer)
	}
}
