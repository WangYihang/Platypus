package artifact

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/fstest"
)

func TestFSStore(t *testing.T) {
	s := NewFSStore(fstest.MapFS{
		"manifest/stable.json":                    {Data: []byte(`{}`)},
		"artifacts/v1/linux/amd64/platypus-agent": {Data: []byte("bin")},
	})
	ctx := context.Background()
	if b, err := s.GetObject(ctx, "manifest/stable.json"); err != nil || string(b) != "{}" {
		t.Fatalf("GetObject = %q, %v", b, err)
	}
	r, n, _, err := s.GetObjectReader(ctx, "artifacts/v1/linux/amd64/platypus-agent")
	if err != nil || n != 3 {
		t.Fatalf("GetObjectReader: n=%d err=%v", n, err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "bin" {
		t.Errorf("read %q", b)
	}
	if _, err := s.GetObject(ctx, "../etc/passwd"); err == nil {
		t.Error("traversal key accepted")
	}
}

func TestUnavailable(t *testing.T) {
	u := Unavailable{Reason: "no release"}
	if _, err := u.GetObject(context.Background(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("GetObject err = %v", err)
	}
	if _, _, _, err := u.GetObjectReader(context.Background(), "x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("GetObjectReader err = %v", err)
	}
}
