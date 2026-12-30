package api

import (
	"encoding/base64"
	"strings"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/shellquote"
	"github.com/WangYihang/Platypus/pkg/options"
)

// downloader makes the install one-liners of one tool on one family of
// systems: for a script or a bundle, with or without the check of the
// certificate. All of them are here, so that the option of a tool that skips
// the check, and the way it is given the server's CA, are in one place.
type downloader struct {
	name     string
	osFamily string // "unix" | "windows"
	render   func(url string, opts renderOpts) string
}

// renderOpts collapses the {script, bundle} × {insecure, strict}
// matrix into flags. Each downloader handles every corner of that grid
// in one function.
type renderOpts struct {
	// asBundle=true gives the fetched pinst_ token to platypus-agent, in
	// PLATYPUS_INSTALL_TOKEN. asBundle=false writes the fetched script to a
	// file and runs it once the download is whole.
	asBundle bool
	// insecure=true emits the per-tool skip-cert flavour
	// (-k / --no-check-certificate / ServerCertificateValidationCallback).
	// false checks the certificate: with the system roots, and with
	// caPEM too when it is set.
	insecure bool
	// caPEM, when set on a strict (insecure=false) script command, is
	// the CA behind the server's certificate. The command carries it
	// and the tool checks the server with it, so a wrong certificate
	// reaches nothing and a renewed one under the same CA keeps
	// working. Empty for a public certificate: the system roots check
	// it, and the command stays short. Bundle commands ignore it: the
	// agent CLI pins the server key itself.
	caPEM string
	// serverKey, when set on a bundle command, is passed to the agent
	// as --server-key. The flag beats the key inside the fetched
	// bundle, so the pin comes from the command the admin copied out
	// of the authenticated Web UI rather than from the download.
	// base64url, so shell-safe unquoted.
	serverKey string
}

// agentFlags renders the extra platypus-agent flags for a bundle
// command (with a leading space), or "". With "=", as a key may start with "-".
func agentFlags(opts renderOpts) string {
	if opts.serverKey == "" {
		return ""
	}
	return " --server-key=" + opts.serverKey
}

const (
	osFamilyUnix    = "unix"
	osFamilyWindows = "windows"
)

// installDownloaders are the tools that the wizard offers, in this order; the
// default of each system comes first.
var installDownloaders = []downloader{
	// --- unix ---
	{name: "curl", osFamily: osFamilyUnix, render: renderCurl},
	{name: "wget", osFamily: osFamilyUnix, render: renderWget},
	{name: "python3", osFamily: osFamilyUnix, render: renderPython3},
	{name: "php", osFamily: osFamilyUnix, render: renderPHP},
	{name: "ruby", osFamily: osFamilyUnix, render: renderRuby},
	// What the BSDs have without a package.
	{name: "fetch", osFamily: osFamilyUnix, render: renderFetch},
	{name: "ftp-openbsd", osFamily: osFamilyUnix, render: renderFtpOpenBSD},
	{name: "ftp-netbsd", osFamily: osFamilyUnix, render: renderFtpNetBSD},

	// --- windows ---
	{name: "powershell", osFamily: osFamilyWindows, render: renderPowerShell},
	{name: "pwsh", osFamily: osFamilyWindows, render: renderPwsh},
}

// downloaderOSFamily maps GOOS-ish target_os strings to the family
// the registry filters by. Empty / unrecognised → unix (the wizard's
// "skip OS picker" path falls here, and the unix script the
// distributor serves is the broader default anyway).
func downloaderOSFamily(targetOS string) string {
	if strings.EqualFold(targetOS, "windows") {
		return osFamilyWindows
	}
	return osFamilyUnix
}

// renderInstallCommandsFor returns the install commands for targetOS by
// downloader, once without the check of the certificate and once with it, and
// the default of each. The caller puts download_tls=insecure into the insecure
// URL, so that the script behaves the same (renderInstallCommands). caPEM is
// the server's CA, carried by the strict commands.
func renderInstallCommandsFor(url, targetOS, caPEM string) (
	insecureCommands, strictCommands map[string]string,
	insecureDefault, strictDefault string,
) {
	return renderCommandsForURLs(url, url, targetOS, false, "", caPEM)
}

// renderBundleCommandsFor is the bundle-shape sibling: same registry,
// same flavours, but the rendered command runs `platypus-agent` on
// the fetched pinst_ token instead of running a downloaded script.
// Bundle URLs use the same value for both flavours. The strict bundle
// carries the same CA as the strict script, so the fetch that gets the
// token is checked the same way; the agent CLI still handles its own trust.
func renderBundleCommandsFor(url, targetOS, serverKey, caPEM string) (
	insecureCommands, strictCommands map[string]string,
	insecureDefault, strictDefault string,
) {
	return renderCommandsForURLs(url, url, targetOS, true, serverKey, caPEM)
}

// renderCommandsForURLs is the shared driver. Walks the registry
// filtered by OS family, runs each entry's render twice (insecure +
// strict) against potentially-distinct URLs, records the first
// family entry's render as the family default. caPEM is given only to
// the strict render.
func renderCommandsForURLs(insecureURL, strictURL, targetOS string, asBundle bool, serverKey, caPEM string) (
	insecure, strict map[string]string,
	insecureDefault, strictDefault string,
) {
	family := downloaderOSFamily(targetOS)
	insecure = make(map[string]string, 4)
	strict = make(map[string]string, 4)
	for _, d := range installDownloaders {
		if d.osFamily != family {
			continue
		}
		insecureCmd := d.render(insecureURL, renderOpts{asBundle: asBundle, insecure: true, serverKey: serverKey})
		strictCmd := d.render(strictURL, renderOpts{asBundle: asBundle, insecure: false, serverKey: serverKey, caPEM: caPEM})
		insecure[d.name] = insecureCmd
		strict[d.name] = strictCmd
		if insecureDefault == "" {
			insecureDefault = insecureCmd
			strictDefault = strictCmd
		}
	}
	return insecure, strict, insecureDefault, strictDefault
}

// Unix tools fetch the URL to stdout. Every command is wrapped as
// `sh -c '<body>' sh <url> [<ca>]` so it pastes into csh and fish as well as
// bash, zsh and dash: the body is a fixed string with no single quote of its
// own, and the URL and the CA ride in as the positional parameters $1 and $2.
// A script goes to a temporary file and is run; the fetched script is one
// function that only its last line calls, so a download cut short runs nothing
// (internal/core.renderInstallScriptForPlatforms). A bundle gives the fetched
// pinst_ token to platypus-agent. There is no fallback to the system roots
// behind a carried CA: a wrong or changed certificate reaches nothing.

// dlFailed is printed, and the command exits non-zero, when the download does
// not finish, so a silent tool (wget -q) still says something and the script's
// exit code is not swallowed by a trailing cleanup. Neutral on purpose.
const dlFailed = "platypus: the download did not finish; check the address and its certificate. Nothing was run."

// markerCheck is the shell test that a fetched script arrived whole: its end
// marker is present. The marker is double-quoted so its leading "#" is a
// literal, not the start of a shell comment; the whole test has no single
// quote, so it rides inside a shcWrap body. grep -F keeps the marker a fixed
// string.
var markerCheck = `grep -qF "` + core.InstallScriptEndMarker + `" "$s"`

// unixFetch is a tool's "fetch $1 to stdout" command in its three trust
// flavours, each written without a single quote. withCA names the CA file as
// "$c" and is "" for a tool that cannot take one. guard, when set, runs first
// and may refuse the tool; it ends with ";".
type unixFetch struct {
	system   string
	insecure string
	withCA   string
	guard    string
}

// shcWrap wraps a single-quote-free body as `sh -c '<body>' sh <args...>`, so
// the user's own shell (csh and fish included) only parses single-quoted tokens
// with no quote inside them. The body runs under sh with the URL as $1 and, for
// a CA command, the CA as $2.
func shcWrap(body string, args ...string) string {
	out := "sh -c " + shellquote.Sh(body) + " sh"
	for _, a := range args {
		out += " " + shellquote.Sh(a)
	}
	return out
}

// caArg turns a PEM into the one-line value of $2 that `printf %b "$2"` writes
// back as the CA file, with "\n" for each newline.
func caArg(caPEM string) string {
	return strings.ReplaceAll(strings.TrimSpace(caPEM), "\n", `\n`) + `\n`
}

// assembleUnix builds the pasteable one-liner for opts from a tool's fetch
// flavours (see the block comment above).
func assembleUnix(url string, f unixFetch, opts renderOpts) string {
	fetch, withCA := f.system, false
	switch {
	case opts.insecure:
		fetch = f.insecure
	case opts.caPEM != "" && f.withCA != "":
		fetch, withCA = f.withCA, true
	}
	var b strings.Builder
	b.WriteString(f.guard)
	if withCA {
		b.WriteString(`c=$(mktemp) || exit 1; printf %b "$2" >"$c"; `)
	}
	if opts.asBundle {
		// A bundle download must not be empty: a tool that reports success on a
		// zero-length answer (no Content-Length, a cut connection) would
		// otherwise feed platypus-agent an empty token.
		b.WriteString(`t=$(` + fetch + `); r=$?; `)
		if withCA {
			b.WriteString(`rm -f "$c"; `)
		}
		b.WriteString(`{ [ "$r" -eq 0 ] && [ -n "$t" ]; } || { echo "` + dlFailed + `" >&2; exit 1; }; `)
		b.WriteString(`export ` + options.EnvInstallToken + `="$t"; exec platypus-agent` + agentFlags(opts))
	} else {
		// A script download must carry its end marker: the served script ends
		// with it, so a tool that reports success on an empty or cut answer is
		// caught here for every tool in one place, not just the few that check
		// inside their own fetch.
		b.WriteString(`s=$(mktemp) || exit 1; if ` + fetch + ` >"$s" && ` + markerCheck + `; then sh "$s"; r=$?; else echo "` + dlFailed + `" >&2; r=1; fi; `)
		if withCA {
			b.WriteString(`rm -f "$c" "$s"; `)
		} else {
			b.WriteString(`rm -f "$s"; `)
		}
		b.WriteString(`exit "$r"`)
	}
	args := []string{url}
	if withCA {
		args = append(args, caArg(opts.caPEM))
	}
	return shcWrap(b.String(), args...)
}

func renderCurl(url string, opts renderOpts) string {
	// --tlsv1.2 sidesteps macOS LibreSSL curl's TLS 1.0 ClientHello downgrade;
	// --proto-redir =https refuses a redirect to anything but https.
	const c = "curl -fsSL --tlsv1.2 --proto-redir =https"
	return assembleUnix(url, unixFetch{
		system:   c + ` "$1"`,
		insecure: c + ` -k "$1"`,
		withCA:   c + ` --cacert "$c" "$1"`,
	}, opts)
}

func renderWget(url string, opts renderOpts) string {
	// BusyBox wget does not verify the certificate at all (and does not know
	// --ca-certificate), so refuse it and name curl rather than fetch
	// unchecked. The server never redirects this download, so --max-redirect=0
	// refuses every redirect, including one to http (which --https-only, meant
	// for recursive fetches, does not stop on its own).
	guard := `if wget --help 2>&1 | grep -qi busybox; then echo "platypus: this wget does not verify TLS; use the curl command" >&2; exit 1; fi; `
	const w = "wget --max-redirect=0 -qO-"
	return assembleUnix(url, unixFetch{
		guard:    guard,
		system:   w + ` "$1"`,
		insecure: w + ` --no-check-certificate "$1"`,
		withCA:   w + ` --ca-certificate="$c" "$1"`,
	}, opts)
}

func renderPython3(url string, opts renderOpts) string {
	// The URL is sys.argv[1] and the CA file, when used, sys.argv[2]. The code
	// has no single quote and no $, so it rides in the body in double quotes.
	return assembleUnix(url, unixFetch{
		system:   `python3 -c "import sys,urllib.request as u;print(u.urlopen(sys.argv[1]).read().decode())" "$1"`,
		insecure: `python3 -c "import ssl,sys,urllib.request as u;print(u.urlopen(sys.argv[1],context=ssl._create_unverified_context()).read().decode())" "$1"`,
		withCA:   `python3 -c "import ssl,sys,urllib.request as u;print(u.urlopen(sys.argv[1],context=ssl.create_default_context(cafile=sys.argv[2])).read().decode())" "$1" "$c"`,
	}, opts)
}

func renderPHP(url string, opts renderOpts) string {
	// $argv must reach PHP, not the shell: in the body it is \$argv, which the
	// body's outer single quotes keep literal and sh then unescapes. $d is the
	// fetched body, which file_get_contents returns false for on a failed
	// request (an impostor, an expired certificate, a 410); false prints as the
	// empty string, so assembleUnix's completeness check then refuses it along
	// with every other tool's empty or cut answer.
	fetch := func(arg string) string { return `php -r "\$d=` + arg + `;echo \$d;"` }
	return assembleUnix(url, unixFetch{
		system:   fetch(`file_get_contents(\$argv[1])`) + ` "$1"`,
		insecure: fetch(`file_get_contents(\$argv[1],false,stream_context_create([\"ssl\"=>[\"verify_peer\"=>false,\"verify_peer_name\"=>false]]))`) + ` "$1"`,
		withCA:   fetch(`file_get_contents(\$argv[1],false,stream_context_create([\"ssl\"=>[\"cafile\"=>\$argv[2]]]))`) + ` "$1" "$c"`,
	}, opts)
}

func renderRuby(url string, opts renderOpts) string {
	// URI.open raises on a failed request (a non-zero exit, which assembleUnix
	// treats as a failed fetch); a cut body that still reads is caught by the
	// shared completeness check.
	fetch := func(arg string) string { return `ruby -ropen-uri -e "print ` + arg + `.read"` }
	return assembleUnix(url, unixFetch{
		system:   fetch(`URI.open(ARGV[0])`) + ` "$1"`,
		insecure: fetch(`URI.open(ARGV[0],ssl_verify_mode: 0)`) + ` "$1"`,
		withCA:   fetch(`URI.open(ARGV[0],ssl_ca_cert: ARGV[1])`) + ` "$1" "$c"`,
	}, opts)
}

// renderFetch is for FreeBSD.
func renderFetch(url string, opts renderOpts) string {
	return assembleUnix(url, unixFetch{
		system:   `fetch -qo - "$1"`,
		insecure: `fetch -qo - --no-verify-peer --no-verify-hostname "$1"`,
		withCA:   `fetch -qo - --ca-cert="$c" "$1"`,
	}, opts)
}

// The ftp of OpenBSD and that of NetBSD are different programs: they turn the
// check of the certificate off, and take a CA, in different ways.
func renderFtpOpenBSD(url string, opts renderOpts) string {
	return assembleUnix(url, unixFetch{
		system:   `ftp -VMo - "$1"`,
		insecure: `ftp -VMo - -S dont "$1"`,
		withCA:   `ftp -VMo - -S cafile="$c" "$1"`,
	}, opts)
}

func renderFtpNetBSD(url string, opts renderOpts) string {
	return assembleUnix(url, unixFetch{
		system:   `ftp -Vo - "$1"`,
		insecure: `FTPSSLNOVERIFY=1 ftp -Vo - "$1"`,
		withCA:   `SSL_CERT_FILE="$c" ftp -Vo - "$1"`,
	}, opts)
}

func renderPowerShell(url string, opts renderOpts) string {
	// Windows PowerShell 5.1 defaults SecurityProtocol to Ssl3|Tls
	// (TLS 1.0), which the ingress listener rejects (MinVersion=
	// TLS 1.2). Force Tls12 BEFORE the request regardless of trust
	// mode so the protocol layer succeeds.
	setup := "[Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12;"
	switch {
	case opts.insecure:
		setup += core.PS1AcceptAnyCert + ";"
	case opts.caPEM != "":
		// PowerShell 5.1 has no option for a CA; a small compiled class
		// accepts the certificate only if the system or this CA vouches
		// for it, and only for the right name. It stays without `$` and
		// `"` so the command can be pasted into cmd.exe.
		setup += core.PS1ServerCAInline(base64.StdEncoding.EncodeToString([]byte(opts.caPEM))) + ";"
	}
	if opts.asBundle {
		body := setup + ps1Bundle("Invoke-RestMethod -UseBasicParsing -Uri "+shellquote.PowerShell(url), opts)
		return `powershell -ExecutionPolicy Bypass -Command "& { ` + body + ` }"`
	}
	body := setup + "iwr -useb " + shellquote.PowerShell(url) + " | iex"
	return `powershell -ExecutionPolicy Bypass -Command "` + body + `"`
}

// ps1Bundle starts the agent with what fetch returns, in the environment, and
// removes that when the agent ends or fetch fails, which starts no agent. It has
// neither `$` nor `"`, so that it can be pasted into cmd.exe and PowerShell.
func ps1Bundle(fetch string, opts renderOpts) string {
	return "Set-Variable ErrorActionPreference Stop;" +
		"try { Set-Item Env:" + options.EnvInstallToken + " (" + fetch + "); & platypus-agent.exe" + agentFlags(opts) + " } " +
		"finally { Remove-Item Env:" + options.EnvInstallToken + " -ErrorAction Ignore }; " +
		"exit (Get-Variable LASTEXITCODE -ValueOnly)"
}

func renderPwsh(url string, opts renderOpts) string {
	// pwsh (PowerShell 7+) inherits system-default protocols (TLS
	// 1.2/1.3) on every supported Windows; the SecurityProtocol force
	// is defensive for hosts that disabled 1.2. -SkipCertificateCheck
	// is the PS 7+ replacement for the callback hack. PS 7 has no inline
	// CA option, so a strict command relies on the system store; the
	// page offers Windows PowerShell 5.1 as the trusted-CA way.
	setup := "[Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12;"
	skip := ""
	if opts.insecure {
		skip = "-SkipCertificateCheck "
	}
	if opts.asBundle {
		body := setup + ps1Bundle("Invoke-RestMethod "+skip+"-UseBasicParsing -Uri "+shellquote.PowerShell(url), opts)
		return `pwsh -ExecutionPolicy Bypass -Command "& { ` + body + ` }"`
	}
	body := setup + "iwr -useb " + skip + shellquote.PowerShell(url) + " | iex"
	return `pwsh -ExecutionPolicy Bypass -Command "` + body + `"`
}
