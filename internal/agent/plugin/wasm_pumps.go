package plugin

import (
	"context"
	"io"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// pumpInboundFrames puts the data of INBOUND frames into s.inbound until
// KIND_EOF, an error of the wire or the end of ctx. Then it closes the channel
// and sets inboundEOF; the plugin sees the same end in each case. OUTBOUND
// frames, which the server must not send, are dropped.
func pumpInboundFrames(ctx context.Context, r io.Reader, s *streamCtx) {
	defer func() {
		if !s.inboundEOF.Swap(true) {
			close(s.inbound)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		var frame v2pb.PluginStreamFrame
		if err := link.ReadFrame(r, &frame); err != nil {
			return // EOF / peer close / parse error → close channel via defer
		}
		if frame.GetSource() != v2pb.PluginStreamFrame_SOURCE_INBOUND {
			continue // server bug; tolerate by skipping
		}
		switch frame.GetKind() {
		case v2pb.PluginStreamFrame_KIND_DATA:
			select {
			case s.inbound <- frame.GetData():
			case <-ctx.Done():
				return
			}
		case v2pb.PluginStreamFrame_KIND_EOF, v2pb.PluginStreamFrame_KIND_ERROR:
			return // close channel via defer
		}
	}
}

// pumpOutboundFrames sends each chunk of s.outbound as an OUTBOUND frame, and
// KIND_EOF once the channel is closed. An error of the wire is returned, so
// that the caller ends the method: nothing takes its writes any more.
func pumpOutboundFrames(ctx context.Context, w io.Writer, s *streamCtx) error {
	for {
		select {
		case b, ok := <-s.outbound:
			if !ok {
				_ = link.WriteFrame(w, &v2pb.PluginStreamFrame{
					Source: v2pb.PluginStreamFrame_SOURCE_OUTBOUND,
					Kind:   v2pb.PluginStreamFrame_KIND_EOF,
				})
				return nil
			}
			if err := link.WriteFrame(w, &v2pb.PluginStreamFrame{
				Source: v2pb.PluginStreamFrame_SOURCE_OUTBOUND,
				Kind:   v2pb.PluginStreamFrame_KIND_DATA,
				Data:   b,
			}); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
