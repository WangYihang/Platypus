package main

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// installed are the plugins of one host. A new host has none, and the server
// sends it every one: by far the most that ever goes to it.
type installed struct {
	all []*v2pb.PluginInfo

	mu sync.Mutex
	// only, unless nil, are the ids that it has; nil is all.
	only map[string]bool
	// began is when a new host was there, and usable how long it took from then
	// until it had what a terminal, commands and files need.
	began  time.Time
	usable time.Duration
}

// lastToBeUsable is the last plugin of those that people wait for.
const lastToBeUsable = "com.platypus.sys-files-write"

func (p *installed) list() []*v2pb.PluginInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.only == nil {
		return p.all
	}
	var out []*v2pb.PluginInfo
	for _, info := range p.all {
		if p.only[info.GetId()] {
			out = append(out, info)
		}
	}
	return out
}

func (p *installed) add(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.only != nil {
		p.only[id] = true
		if id == lastToBeUsable && p.usable == 0 {
			p.usable = time.Since(p.began)
		}
	}
}

// serve lists and installs, as the plugin runtime does, but keeps only the id
// of what it is sent.
func (p *installed) serve(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.PluginMgmtRequest) error {
	defer func() { _ = stream.Close() }()
	switch op := req.GetOp().(type) {
	case *v2pb.PluginMgmtRequest_List:
		return link.WriteFrame(stream, &v2pb.PluginMgmtResponse{Result: &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{Plugins: p.list(), TakesGzip: true}}})
	case *v2pb.PluginMgmtRequest_Install:
		for {
			var chunk v2pb.PluginInstallChunk
			if err := link.ReadFrame(stream, &chunk); err != nil {
				return err
			}
			if chunk.GetLast() && chunk.GetKind() == v2pb.PluginInstallChunk_KIND_SIGNATURE {
				break
			}
		}
		work(ctx, "install")
		p.add(op.Install.GetPluginId())
		return link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
	}
	return link.WriteFrame(stream, &v2pb.PluginMgmtResponse{Error: "a simulated agent only lists and installs plugins"})
}

// usable is how long each new host waited for a terminal and files.
func (f *fleet) usable() (waited []time.Duration) {
	for _, p := range f.has {
		if p == nil {
			continue
		}
		p.mu.Lock()
		if p.usable > 0 {
			waited = append(waited, p.usable)
		}
		p.mu.Unlock()
	}
	return waited
}
