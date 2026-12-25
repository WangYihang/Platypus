//go:build !linux && !windows

package drop

import (
	"context"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func ofTerminal(context.Context, int) *v2pb.DropPlaceReply { return unsure(whySystem) }

func ofDesktop(context.Context, *v2pb.DropDesktop) *v2pb.DropPlaceReply { return unsure(whySystem) }
