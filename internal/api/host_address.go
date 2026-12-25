package api

import (
	"net/http"
	"net/netip"
	"strings"

	"github.com/WangYihang/Platypus/internal/ipinfo"
)

// hostAddress is the public address of the host that sent r, "" if the server
// sees that of something between: client is what gin makes of the request, and
// plain is --listen-plain.
func hostAddress(r *http.Request, client string, plain bool) string {
	ip, err := netip.ParseAddr(client)
	if err != nil {
		return ""
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	ip = ip.Unmap().WithZone("")
	if peer.Addr().Unmap().WithZone("") == ip && (plain || forwarded(r.Header)) {
		return "" // a proxy that is not trusted
	}
	if !namesOnly(r.Header, ip) {
		return ""
	}
	public, _ := ipinfo.Public(ip.String())
	return public
}

var forwardHeaders = []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "Cf-Connecting-Ip", "True-Client-Ip"}

func forwarded(h http.Header) bool {
	for _, name := range forwardHeaders {
		if h.Get(name) != "" {
			return true
		}
	}
	return false
}

// namesOnly: the headers name no other address as the first one, as they do
// when a trusted proxy is itself behind another one, such as a CDN.
func namesOnly(h http.Header, ip netip.Addr) bool {
	first, _, _ := strings.Cut(h.Get("X-Forwarded-For"), ",")
	for _, v := range []string{first, h.Get("Cf-Connecting-Ip"), h.Get("True-Client-Ip")} {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if a, err := netip.ParseAddr(v); err != nil || a.Unmap() != ip {
			return false
		}
	}
	return true
}
