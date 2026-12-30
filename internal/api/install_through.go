package api

import (
	"time"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/relay"
)

// installThrough returns the commands of an install link that go through other
// hosts (#595), and until when: they begin with the link, which may end first.
// caPEM is the server's own CA (empty when the server has none). Unlike the
// direct command, the through-command carries it whatever the address check
// made of the address: the gateway reaches the server over its own link and
// ignores the command's address, so the certificate that arrives is the
// server's own even when the address is a public proxy. The command tries the
// carried CA first, then the system roots, so a host in between behind a
// public-certificate proxy still enrols on the second try.
func installThrough(res *enrollment.InstallArtifact, caPEM string) ([]installThroughHost, *time.Time) {
	if res.Through == nil || downloaderOSFamily(res.TargetOS) == osFamilyWindows {
		return nil, nil
	}
	var out []installThroughHost
	for _, g := range res.Through.Gateways {
		for _, a := range g.Addrs {
			out = append(out, installThroughHost{
				HostID: g.HostID, Hostname: g.Hostname, Address: a,
				Command: renderThrough(relay.ProxyURL(a, res.Through.Ticket), res.ServerEndpoint, res.PlaintextDownloadToken, caPEM),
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
// between could put its own script in place of the server's. It fetches to a
// temp file and runs the script only when it arrived whole (its end marker is
// present), so a download cut short by the host in between runs nothing and the
// command exits non-zero (rather than piping curl into sh, where sh's exit code
// would hide it). It exports PLATYPUS_ENROLL_THROUGH so the fetched script's own
// download of the agent goes through the same host.
//
// The gateway reaches the server by its own path, not the address in this
// command, so the certificate that arrives may be the server's own (behind its
// CA) or a proxy's public one — the command cannot know which. So when the
// server has a CA of its own, the command carries it and tries twice: first
// against the carried CA, then against the system's roots. Both check the name,
// so neither try is unchecked; the second runs only when the first ran nothing
// (a certificate failure, or a fetch that did not complete). With no CA of its
// own (a public certificate) the single try uses the system's roots.
func renderThrough(through, endpoint, token, caPEM string) string {
	url := "https://" + endpoint + "/api/v1/install/" + token
	const get = `curl -fsSL --tlsv1.2 --proto-redir =https --proxy-insecure --noproxy - -x "$PLATYPUS_ENROLL_THROUGH"`
	const set = `export PLATYPUS_ENROLL_THROUGH="$1"; `
	// clause fetches with fetchCmd to "$s" and, only when it arrived whole,
	// runs it; kw is "if" for the first attempt and "elif" for the fallback.
	clause := func(kw, fetchCmd string) string {
		return kw + ` ` + fetchCmd + ` >"$s" && ` + markerCheck + `; then sh "$s"; r=$?; `
	}
	const tail = `else echo "` + dlFailed + `" >&2; r=1; fi; `
	if caPEM == "" {
		body := set + `s=$(mktemp) || exit 1; ` + clause("if", get+` "$2"`) + tail + `rm -f "$s"; exit "$r"`
		return shcWrap(body, through, url)
	}
	body := set + `c=$(mktemp) || exit 1; printf %b "$3" >"$c"; s=$(mktemp) || exit 1; ` +
		clause("if", get+` --cacert "$c" "$2"`) +
		clause("elif", get+` "$2"`) +
		tail + `rm -f "$c" "$s"; exit "$r"`
	return shcWrap(body, through, url, caArg(caPEM))
}
