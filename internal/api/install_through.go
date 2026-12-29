package api

import (
	"time"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/relay"
)

// installThrough returns the commands of an install link that go through other
// hosts (#595), and until when: they begin with the link, which may end first.
// caPEM is the CA the command carries, the same one the direct command carries
// (nil when the certificate at the address is not the server's own), so a host
// in between behind a public-certificate proxy does not get a CA that would
// reject the proxy's certificate.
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
// between could put its own script in place of the server's. When the command
// carries the server's CA it checks only against it, with no fallback to the
// system's roots, so a wrong certificate reaches nothing. It fetches to a temp
// file and only then runs it, keeping the fetch's exit code, so a download cut
// short by the host in between runs nothing and the command exits non-zero
// (rather than piping curl into sh, where sh's exit code would hide it). It
// exports PLATYPUS_ENROLL_THROUGH so the fetched script's own download of the
// agent goes through the same host.
func renderThrough(through, endpoint, token, caPEM string) string {
	url := "https://" + endpoint + "/api/v1/install/" + token
	const get = `curl -fsSL --tlsv1.2 --proto-redir =https --proxy-insecure --noproxy - -x "$PLATYPUS_ENROLL_THROUGH"`
	const set = `export PLATYPUS_ENROLL_THROUGH="$1"; `
	// run fetches with fetchCmd to a temp file, runs it only on success, and
	// keeps the fetch's exit code; cleanup removes the temp files at the end.
	run := func(fetchCmd, cleanup string) string {
		return set + `s=$(mktemp) || exit 1; if ` + fetchCmd + ` >"$s"; then sh "$s"; r=$?; else echo "` + dlFailed + `" >&2; r=1; fi; ` + cleanup + ` exit "$r"`
	}
	if caPEM == "" {
		return shcWrap(run(get+` "$2"`, `rm -f "$s";`), through, url)
	}
	body := `c=$(mktemp) || exit 1; printf %b "$3" >"$c"; ` + run(get+` --cacert "$c" "$2"`, `rm -f "$c" "$s";`)
	return shcWrap(body, through, url, caArg(caPEM))
}
