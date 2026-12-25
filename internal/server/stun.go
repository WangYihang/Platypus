package server

import (
	"context"
	"net"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/stun"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// startSTUN tells agents their address over UDP until ctx ends. The server
// does without it when the port cannot be opened.
func startSTUN(ctx context.Context, cfg *config.Options) core.STUN {
	addr := cfg.STUNAddr()
	if addr == "" {
		return core.STUN{}
	}
	srv, err := stun.Listen(ctx, addr)
	if err != nil {
		log.L.Warn("stun_off", "listen", addr, "error", err.Error(),
			"hint", "agents find their public address in another way; choose another address with --stun-listen, or off")
		return core.STUN{}
	}
	go srv.Serve(ctx)
	log.L.Info("stun_ready", "listen", srv.Addr().String())
	here := core.STUN{On: true}
	if cfg.STUNListen != "" {
		here.Port = srv.Addr().(*net.UDPAddr).Port
	}
	return here
}
