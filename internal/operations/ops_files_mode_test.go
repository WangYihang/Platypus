package operations

import (
	"os"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestFileEntry_TypeAndMode(t *testing.T) {
	for _, tc := range []struct {
		name      string
		in        *v2pb.FileEntry
		typ, mode string
	}{
		{"file", &v2pb.FileEntry{Mode: 0o100644, ModeKnown: true}, "file", "-rw-r--r--"},
		{"directory", &v2pb.FileEntry{Mode: 0o040755, ModeKnown: true}, "dir", "drwxr-xr-x"},
		{"sticky directory", &v2pb.FileEntry{Mode: 0o041777, ModeKnown: true}, "dir", "dtrwxrwxrwx"},
		{"link", &v2pb.FileEntry{Mode: 0o120777, ModeKnown: true}, "symlink", "Lrwxrwxrwx"},
		{"real 000", &v2pb.FileEntry{Mode: 0o100000, ModeKnown: true}, "file", "----------"},
		{"unknown file", &v2pb.FileEntry{Mode: 0o100000}, "file", ""},
		{"unknown directory", &v2pb.FileEntry{Mode: 0o040000}, "dir", ""},
		{"os.FileMode of an older agent", &v2pb.FileEntry{Mode: uint32(os.ModeDir | 0o755)}, "dir", "drwxr-xr-x"},
	} {
		if got := fileEntry(tc.in); got.Type != tc.typ || got.Mode != tc.mode {
			t.Errorf("%s: type %q mode %q, want %q %q", tc.name, got.Type, got.Mode, tc.typ, tc.mode)
		}
	}
}
