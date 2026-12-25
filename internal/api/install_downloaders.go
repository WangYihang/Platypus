package api

import (
	"strings"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/shellquote"
)

// downloader makes the install one-liners of one tool on one family of
// systems: for a script or a bundle, with or without the check of the
// certificate. All of them are here, so that the option of a tool that skips
// the check is in one place.
type downloader struct {
	name     string
	osFamily string // "unix" | "windows"
	render   func(url string, opts renderOpts) string
}

// renderOpts collapses the {script, bundle} × {insecure, strict}
// matrix into two flags. Each downloader handles all four corners
// of that grid in one function.
type renderOpts struct {
	// asBundle=true wraps the fetch in `platypus-agent "$(...)"` (or
	// PowerShell equivalent) so the resulting pinst_ token is fed to
	// the agent CLI. asBundle=false pipes the fetch into `| sh` /
	// `| iex` for direct shell execution.
	asBundle bool
	// insecure=true emits the per-tool skip-cert flavour
	// (-k / --no-check-certificate / ServerCertificateValidationCallback).
	// false omits those flags for prod servers with a real cert.
	insecure bool
	// serverKey, when set on a bundle command, is passed to the agent
	// as --server-key. The flag beats the key inside the fetched
	// bundle, so the pin comes from the command the admin copied out
	// of the authenticated Web UI rather than from the (possibly
	// unverified, -k) download. base64url, so shell-safe unquoted.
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
// URL, so that the script behaves the same (renderInstallCommands).
func renderInstallCommandsFor(url, targetOS string) (
	insecureCommands, strictCommands map[string]string,
	insecureDefault, strictDefault string,
) {
	return renderCommandsForURLs(url, url, targetOS, false, "")
}

// renderBundleCommandsFor is the bundle-shape sibling: same registry,
// same flavours, but the rendered command runs `platypus-agent` on
// the fetched pinst_ token instead of piping the body to a shell.
// Bundle URLs use the same value for both flavours — the agent CLI
// handles trust independently and ignores skip_verify.
func renderBundleCommandsFor(url, targetOS, serverKey string) (
	insecureCommands, strictCommands map[string]string,
	insecureDefault, strictDefault string,
) {
	return renderCommandsForURLs(url, url, targetOS, true, serverKey)
}

// renderCommandsForURLs is the shared driver. Walks the registry
// filtered by OS family, runs each entry's render twice (insecure +
// strict) against potentially-distinct URLs, records the first
// family entry's render as the family default.
func renderCommandsForURLs(insecureURL, strictURL, targetOS string, asBundle bool, serverKey string) (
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
		strictCmd := d.render(strictURL, renderOpts{asBundle: asBundle, insecure: false, serverKey: serverKey})
		insecure[d.name] = insecureCmd
		strict[d.name] = strictCmd
		if insecureDefault == "" {
			insecureDefault = insecureCmd
			strictDefault = strictCmd
		}
	}
	return insecure, strict, insecureDefault, strictDefault
}

// Unix tools print to stdout, and the output goes to `| sh` or into
// `platypus-agent "$(…)"`. For PowerShell the inner command sets the protocol,
// and when insecure the certificate callback, and ends in `| iex` or in the
// arguments of platypus-agent.exe. The URL is quoted for its shell also because
// zsh, the shell of macOS, stops at a "?" that matches no file.

func renderCurl(url string, opts renderOpts) string {
	// --tlsv1.2 sidesteps macOS LibreSSL curl's TLS 1.0 ClientHello
	// downgrade on strict-1.2 servers regardless of trust mode; -k
	// is added only when the operator opted into skip-verify.
	flag := ""
	if opts.insecure {
		flag = "-k "
	}
	fetch := "curl -fsSL --tlsv1.2 " + flag + shellquote.Sh(url)
	return wrapUnix(fetch, opts)
}

func renderWget(url string, opts renderOpts) string {
	flag := ""
	if opts.insecure {
		flag = "--no-check-certificate "
	}
	fetch := "wget -qO- " + flag + shellquote.Sh(url)
	return wrapUnix(fetch, opts)
}

func renderPython3(url string, opts renderOpts) string {
	// Here and in PHP and Ruby the URL is an argument, not part of the code.
	code := `import sys,urllib.request as u;print(u.urlopen(sys.argv[1]).read().decode())`
	if opts.insecure {
		code = `import ssl,sys,urllib.request as u;print(u.urlopen(sys.argv[1],context=ssl._create_unverified_context()).read().decode())`
	}
	return wrapUnix("python3 -c "+shellquote.Sh(code)+" "+shellquote.Sh(url), opts)
}

func renderPHP(url string, opts renderOpts) string {
	code := `echo file_get_contents($argv[1]);`
	if opts.insecure {
		code = `echo file_get_contents($argv[1],false,stream_context_create(["ssl"=>["verify_peer"=>false,"verify_peer_name"=>false]]));`
	}
	return wrapUnix("php -r "+shellquote.Sh(code)+" "+shellquote.Sh(url), opts)
}

func renderRuby(url string, opts renderOpts) string {
	code := `puts URI.open(ARGV[0]).read`
	if opts.insecure {
		code = `puts URI.open(ARGV[0],ssl_verify_mode: 0).read`
	}
	return wrapUnix("ruby -ropen-uri -e "+shellquote.Sh(code)+" "+shellquote.Sh(url), opts)
}

// renderFetch is for FreeBSD.
func renderFetch(url string, opts renderOpts) string {
	flag := ""
	if opts.insecure {
		flag = "--no-verify-peer --no-verify-hostname "
	}
	return wrapUnix("fetch -qo - "+flag+shellquote.Sh(url), opts)
}

// The ftp of OpenBSD and that of NetBSD are different programs: they turn the
// check of the certificate off in different ways.
func renderFtpOpenBSD(url string, opts renderOpts) string {
	flag := ""
	if opts.insecure {
		flag = "-S dont "
	}
	return wrapUnix("ftp -VMo - "+flag+shellquote.Sh(url), opts)
}

func renderFtpNetBSD(url string, opts renderOpts) string {
	env := ""
	if opts.insecure {
		env = "FTPSSLNOVERIFY=1 "
	}
	return wrapUnix(env+"ftp -Vo - "+shellquote.Sh(url), opts)
}

func renderPowerShell(url string, opts renderOpts) string {
	// Windows PowerShell 5.1 defaults SecurityProtocol to Ssl3|Tls
	// (TLS 1.0), which the ingress listener rejects (MinVersion=
	// TLS 1.2). Force Tls12 BEFORE the request regardless of trust
	// mode so the protocol layer succeeds; ServerCertificateValidationCallback
	// is added only when skipping verification.
	setup := "[Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12;"
	if opts.insecure {
		setup += core.PS1AcceptAnyCert + ";"
	}
	if opts.asBundle {
		// Invoke-RestMethod returns the body as a string; parens make
		// it a positional arg to platypus-agent.exe. The whole thing
		// runs in a script block so the SecurityProtocol override is
		// scoped to this invocation only (defensive — we don't want
		// to leave the runspace's TLS state mutated).
		body := setup + "& platypus-agent.exe " + agentFlags(opts) + "(Invoke-RestMethod -UseBasicParsing -Uri " + shellquote.PowerShell(url) + ")"
		return `powershell -ExecutionPolicy Bypass -Command "& { ` + body + ` }"`
	}
	body := setup + "iwr -useb " + shellquote.PowerShell(url) + " | iex"
	return `powershell -ExecutionPolicy Bypass -Command "` + body + `"`
}

func renderPwsh(url string, opts renderOpts) string {
	// pwsh (PowerShell 7+) inherits system-default protocols (TLS
	// 1.2/1.3) on every supported Windows; the SecurityProtocol
	// force is defensive for hosts that disabled 1.2 at the OS
	// level. -SkipCertificateCheck is the PS 7+ replacement for the
	// callback hack.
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

// wrapUnix takes a bare "fetch URL → stdout" command and wraps it in
// either `| sh` (script) or `platypus-agent "$(...)"` (bundle).
func wrapUnix(fetch string, opts renderOpts) string {
	if opts.asBundle {
		return `platypus-agent ` + agentFlags(opts) + `"$(` + fetch + `)"`
	}
	return fetch + " | sh"
}
