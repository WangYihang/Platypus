//go:build !linux

package diskspace

import (
	"context"
	"runtime"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

var errNotSupported = fail("not_supported", "searching for what uses the space is only supported on Linux, not on %s", runtime.GOOS)

func fileSystems(context.Context) ([]*v2pb.DiskSpaceFileSystem, error) { return nil, errNotSupported }

func search(context.Context, string, *progress) (*v2pb.DiskSpaceResult, error) {
	return nil, errNotSupported
}
