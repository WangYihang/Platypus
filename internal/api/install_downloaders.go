package api

import (
	"encoding/base64"
	"strings"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/shellquote"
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
	// asBundle=true wraps the fetch in `platypus-agent "$(...)"` (or
	// PowerShell equivalent) so the resulting pinst_ token is fed to
	// the agent CLI. asBundle=false writes the fetched script to a file
	// and runs it once the download is whole.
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
// command (with a trailing space), or "". With "=", as a key may start with "-".
func agentFlags(opts renderOpts) string {
	if opts.serverKey == "" {
		return ""
	}
	return "--server-key=" + opts.serverKey + " "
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
// Bundle URLs use the same value for both flavours, and carry no CA —
// the agent CLI handles trust independently and ignores skip_verify.
func renderBundleCommandsFor(url, targetOS, serverKey string) (
	insecureCommands, strictCommands map[string]string,
	insecureDefault, strictDefault string,
) {
	return renderCommandsForURLs(url, url, targetOS, true, serverKey, "")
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

// Unix tools fetch to stdout. For a script the body goes to a temporary file
// and runs only once the download finished whole, so a cut-off download never
// runs half. For a bundle the body is a pinst_ token given to platypus-agent.
// The URL is quoted for its shell also because zsh, the shell of macOS, stops
// at a "?" that matches no file.

// unixFetch is a tool's "fetch URL → stdout" command in its three
// trust flavours. withCA is "" for a tool that cannot be given a CA
// file (then a strict command with a CA falls back to the system roots).
type unixFetch struct {
	system   string // check with the system roots
	insecure string // no check
	withCA   string // check with the CA in the file "$c"
}

// assembleUnix turns a tool's fetch flavours into the pasteable one-liner for
// opts. A bundle keeps the body as an argument to platypus-agent. A script
// goes to a temporary file "$s" and runs only if the download succeeded; a
// strict command with a CA writes it to "$c", tries the CA first and the
// system roots second, so a renewed certificate keeps working and a wrong one
// reaches nothing.
func assembleUnix(f unixFetch, opts renderOpts) string {
	if opts.asBundle {
		body := f.system
		if opts.insecure {
			body = f.insecure
		}
		return `platypus-agent ` + agentFlags(opts) + `"$(` + body + `)"`
	}
	if opts.insecure {
		return runFetchedScript(f.insecure)
	}
	if opts.caPEM != "" && f.withCA != "" {
		// The server has its own CA: check the server only against it.
		// There is no fallback to the system's public roots, so no other
		// certificate — self-signed or publicly issued for the same name —
		// is accepted, and a command whose CA no longer matches fails
		// rather than reaching a server it should not trust.
		ca := caPrintfArg(opts.caPEM)
		return `c=$(mktemp) s=$(mktemp); printf %b ` + ca + ` >"$c" && ` +
			f.withCA + ` >"$s" && sh "$s"; rm -f "$c" "$s"`
	}
	// No CA to carry: the server's certificate is from a public authority,
	// so the tool's default trust store (the system's public roots) is the
	// only check.
	return runFetchedScript(f.system)
}

// runFetchedScript writes a fetch's output to a temporary file and runs it
// only when the fetch succeeded whole.
func runFetchedScript(fetch string) string {
	return `s=$(mktemp) && ` + fetch + ` >"$s" && sh "$s"; rm -f "$s"`
}

// caPrintfArg quotes a CA (PEM) as the argument of `printf %b`, with "\n" for
// each newline so the PEM survives on one line. Same shape as the install that
// goes through another host (install_through.go).
func caPrintfArg(caPEM string) string {
	return shellquote.Sh(strings.ReplaceAll(strings.TrimSpace(caPEM), "\n", `\n`) + `\n`)
}

func renderCurl(url string, opts renderOpts) string {
	// --tlsv1.2 sidesteps macOS LibreSSL curl's TLS 1.0 ClientHello
	// downgrade on strict-1.2 servers regardless of trust mode.
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "curl -fsSL --tlsv1.2 " + q,
		insecure: "curl -fsSL --tlsv1.2 -k " + q,
		withCA:   `curl -fsSL --tlsv1.2 --cacert "$c" ` + q,
	}, opts)
}

func renderWget(url string, opts renderOpts) string {
	// The wget of BusyBox has no option for a CA and stops; the page
	// says so beside wget and names curl.
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "wget -qO- " + q,
		insecure: "wget -qO- --no-check-certificate " + q,
		withCA:   `wget -qO- --ca-certificate="$c" ` + q,
	}, opts)
}

func renderPython3(url string, opts renderOpts) string {
	// Here and in PHP and Ruby the URL is an argument, not part of the
	// code; the CA file, when used, is the next argument.
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "python3 -c " + shellquote.Sh(`import sys,urllib.request as u;print(u.urlopen(sys.argv[1]).read().decode())`) + " " + q,
		insecure: "python3 -c " + shellquote.Sh(`import ssl,sys,urllib.request as u;print(u.urlopen(sys.argv[1],context=ssl._create_unverified_context()).read().decode())`) + " " + q,
		withCA:   "python3 -c " + shellquote.Sh(`import ssl,sys,urllib.request as u;print(u.urlopen(sys.argv[1],context=ssl.create_default_context(cafile=sys.argv[2])).read().decode())`) + " " + q + ` "$c"`,
	}, opts)
}

func renderPHP(url string, opts renderOpts) string {
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "php -r " + shellquote.Sh(`echo file_get_contents($argv[1]);`) + " " + q,
		insecure: "php -r " + shellquote.Sh(`echo file_get_contents($argv[1],false,stream_context_create(["ssl"=>["verify_peer"=>false,"verify_peer_name"=>false]]));`) + " " + q,
		withCA:   "php -r " + shellquote.Sh(`echo file_get_contents($argv[1],false,stream_context_create(["ssl"=>["cafile"=>$argv[2]]]));`) + " " + q + ` "$c"`,
	}, opts)
}

func renderRuby(url string, opts renderOpts) string {
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "ruby -ropen-uri -e " + shellquote.Sh(`puts URI.open(ARGV[0]).read`) + " " + q,
		insecure: "ruby -ropen-uri -e " + shellquote.Sh(`puts URI.open(ARGV[0],ssl_verify_mode: 0).read`) + " " + q,
		withCA:   "ruby -ropen-uri -e " + shellquote.Sh(`puts URI.open(ARGV[0],ssl_ca_cert: ARGV[1]).read`) + " " + q + ` "$c"`,
	}, opts)
}

// renderFetch is for FreeBSD.
func renderFetch(url string, opts renderOpts) string {
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "fetch -qo - " + q,
		insecure: "fetch -qo - --no-verify-peer --no-verify-hostname " + q,
		withCA:   `fetch -qo - --ca-cert="$c" ` + q,
	}, opts)
}

// The ftp of OpenBSD and that of NetBSD are different programs: they turn the
// check of the certificate off, and take a CA, in different ways.
func renderFtpOpenBSD(url string, opts renderOpts) string {
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "ftp -VMo - " + q,
		insecure: "ftp -VMo - -S dont " + q,
		withCA:   `ftp -VMo - -S cafile="$c" ` + q,
	}, opts)
}

func renderFtpNetBSD(url string, opts renderOpts) string {
	q := shellquote.Sh(url)
	return assembleUnix(unixFetch{
		system:   "ftp -Vo - " + q,
		insecure: "FTPSSLNOVERIFY=1 ftp -Vo - " + q,
		withCA:   `SSL_CERT_FILE="$c" ftp -Vo - ` + q,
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
		// Invoke-RestMethod returns the body as a string; parens make
		// it a positional arg to platypus-agent.exe. The whole thing
		// runs in a script block so the SecurityProtocol override is
		// scoped to this invocation only.
		body := setup + "& platypus-agent.exe " + agentFlags(opts) + "(Invoke-RestMethod -UseBasicParsing -Uri " + shellquote.PowerShell(url) + ")"
		return `powershell -ExecutionPolicy Bypass -Command "& { ` + body + ` }"`
	}
	body := setup + "iwr -useb " + shellquote.PowerShell(url) + " | iex"
	return `powershell -ExecutionPolicy Bypass -Command "` + body + `"`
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
		body := setup + "& platypus-agent.exe " + agentFlags(opts) + "(Invoke-RestMethod " + skip + "-UseBasicParsing -Uri " + shellquote.PowerShell(url) + ")"
		return `pwsh -ExecutionPolicy Bypass -Command "& { ` + body + ` }"`
	}
	body := setup + "iwr -useb " + skip + shellquote.PowerShell(url) + " | iex"
	return `pwsh -ExecutionPolicy Bypass -Command "` + body + `"`
}
