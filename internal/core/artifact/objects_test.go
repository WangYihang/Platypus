package artifact

import (
	"context"
	"io"
	"testing"

	"github.com/WangYihang/Platypus/internal/objstore"
)

func TestObjectStore(t *testing.T) {
	ctx := context.Background()
	l, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := &ObjectStore{Objects: l, Root: "releases/"}
	if s.HasReleases(ctx) {
		t.Fatal("empty store reports releases")
	}
	_ = objstore.PutBytes(ctx, l, "releases/manifest/stable.json", []byte("{}"), objstore.PutOptions{})
	_ = objstore.PutBytes(ctx, l, "releases/artifacts/v1/linux/amd64/platypus-agent", []byte("bin"), objstore.PutOptions{})
	if !s.HasReleases(ctx) {
		t.Fatal("manifest not found")
	}
	if b, err := s.GetObject(ctx, "manifest/stable.json"); err != nil || string(b) != "{}" {
		t.Fatalf("manifest = %q, %v", b, err)
	}
	r, n, _, err := s.GetObjectReader(ctx, "artifacts/v1/linux/amd64/platypus-agent")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "bin" || n != 3 {
		t.Fatalf("artifact = %q (%d)", b, n)
	}
	if _, _, _, err := s.GetObjectReader(ctx, "../../etc/passwd"); err == nil {
		t.Fatal("traversal served")
	}
}
