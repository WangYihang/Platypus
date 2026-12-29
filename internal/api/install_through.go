package api

import (
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/relay"
	"github.com/WangYihang/Platypus/internal/shellquote"
)

// installThrough returns the commands of an install link that go through other
// hosts (#595), and until when: they begin with the link, which may end first.
func installThrough(res *enrollment.InstallArtifact) ([]installThroughHost, *time.Time) {
	if res.Through == nil || downloaderOSFamily(res.TargetOS) == osFamilyWindows {
		return nil, nil
	}
	var out []installThroughHost
	for _, g := range res.Through.Gateways {
		for _, a := range g.Addrs {
			out = append(out, installThroughHost{
				HostID: g.HostID, Hostname: g.Hostname, Address: a,
				Command: renderThrough(relay.ProxyURL(a, res.Through.Ticket), res.ServerEndpoint, res.PlaintextDownloadToken, core.InstallTLSCA()),
			})
		}
	}
	until := res.Through.ExpiresAt
	if res.ExpiresAt.Before(until) {
		until = res.ExpiresAt
	}
	return out, &until
}

// renderThrough never skips the check of the server's certificate: the host in
// between could put its own script in place of the server's. When the server
// has its own CA the command carries it and checks only against it, with no
// fallback to the system's roots, so a wrong certificate reaches nothing.
func renderThrough(through, endpoint, token, caPEM string) string {
	get := "curl -fsSL --tlsv1.2 --proto-redir =https --proxy-insecure --noproxy - -x \"$PLATYPUS_ENROLL_THROUGH\""
	url := shellquote.Sh("https://" + endpoint + "/api/v1/install/" + token)
	set := "export PLATYPUS_ENROLL_THROUGH=" + shellquote.Sh(through) + "; "
	if caPEM == "" {
		return set + get + " " + url + " | sh"
	}
	ca := caPrintfArg(caPEM)
	return set + "c=$(mktemp) && printf %b " + ca + " >\"$c\" && " + get + " --cacert \"$c\" " + url + " | sh; rm -f \"$c\""
}
