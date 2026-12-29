package passkey

import (
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/link"
)

// Place is an address of the web UI where passkeys work.
type Place struct {
	// Origin is what the browser signs, and Name, the host in it, what the
	// passkey belongs to.
	Origin, Name string
}

// Reason is why passkeys do not work at an address.
type Reason string

// The reasons.
const (
	IPAddress      Reason = "ip_address"
	QuickTunnel    Reason = "quick_tunnel"
	UnknownAddress Reason = "unknown_address"
	Certificate    Reason = "certificate"
)

// Addresses says where passkeys work.
type Addresses struct {
	// Local also allows http://localhost, for development (--dev).
	Local bool
}

// At is the place of address, the host in the address bar with its port unless
// that is 443, or why there is none. known are the addresses of this server
// (HOST:PORT).
func (a Addresses) At(known []string, address string) (Place, Reason) {
	name := link.NormalizeHost(address)
	if a.Local && name == "localhost" {
		return Place{Origin: "http://" + strings.ToLower(address), Name: name}, ""
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return Place{}, IPAddress
	}
	if strings.HasSuffix(name, ".trycloudflare.com") {
		return Place{}, QuickTunnel
	}
	full := withPort(address)
	if name == "" || name == "localhost" || !slices.ContainsFunc(known, func(k string) bool { return link.SameEndpoint(k, full) }) {
		return Place{}, UnknownAddress
	}
	origin := "https://" + name
	if _, port, _ := net.SplitHostPort(full); port != "443" {
		origin += ":" + port
	}
	return Place{Origin: origin, Name: name}, ""
}

func (a Addresses) fromOrigin(known []string, origin string) (Place, Reason) {
	_, address, _ := strings.Cut(origin, "://")
	at, why := a.At(known, address)
	if why == "" && at.Origin != origin {
		return Place{}, UnknownAddress // another scheme, or not as browsers write it
	}
	return at, why
}

// Names are the hosts of known where a passkey can work.
func (a Addresses) Names(known []string) []string {
	var out []string
	for _, k := range known {
		if at, why := a.At(known, k); why == "" && !slices.Contains(out, at.Name) {
			out = append(out, at.Name)
		}
	}
	if a.Local && !slices.Contains(out, "localhost") {
		out = append(out, "localhost")
	}
	return out
}

// FromURL is the HOST:PORT of an https address of the web UI, else "".
func FromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return withPort(u.Host)
}

func withPort(host string) string {
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), "443")
}
