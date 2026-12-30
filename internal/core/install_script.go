package core

import (
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/shellquote"
	"github.com/WangYihang/Platypus/pkg/installbundle"
)

// serveInstallScript handles GET /api/v1/install/<dl_id>.<secret>, without a
// session. It answers with a shell script, or for ?format=bundle with a
// `pinst_` token for platypus-agent. Either one uses up the install token.
func (d *Distributor) serveInstallScript(c *gin.Context) {
	token := c.Param("token")
	if token == "" {
		c.String(http.StatusBadRequest, "missing install token")
		return
	}
	// The script downloads from the address it was asked for at.
	if _, port, err := net.SplitHostPort(c.Request.Host); err == nil {
		if err := link.CheckPort(port); err != nil {
			c.String(http.StatusBadRequest, "Host header: %s", err)
			return
		}
	}
	// Resolve the server key before consuming the token: a script
	// without it could not enroll, and the token would be burnt.
	pins, err := resolveInstallPins(c.Request.Context())
	if err != nil {
		log.Error("distributor: resolve server link key: %s", err)
		c.String(http.StatusServiceUnavailable, "server link key unavailable")
		return
	}

	if bootstrapRes, ok := resolveBootstrapInstall(c.Request.Context(), token); ok {
		var platforms []ManifestArtifact
		if c.Query("format") != "bundle" {
			platforms = d.LivePlatforms(c.Request.Context()).Artifacts
		}
		writeInstallResponse(c, bootstrapRes, pins, platforms)
		return
	}
	if enrollSvc == nil {
		c.String(http.StatusServiceUnavailable, "server misconfigured: enrollment not enabled")
		return
	}

	res, err := enrollSvc.ConsumeInstallDownload(c.Request.Context(), token, enrollment.ConsumeContext{
		ClientIP: c.ClientIP(),
		ClientUA: c.Request.UserAgent(),
	})
	if err != nil {
		// Malformed / internal errors. Don't leak specifics to the
		// caller; the audit row has everything operators need.
		c.String(http.StatusBadRequest, "invalid install token")
		return
	}
	if status, msg := consumeOutcomeStatus(res.Outcome); status != http.StatusOK {
		c.String(status, "%s", msg)
		return
	}
	var platforms []ManifestArtifact
	if c.Query("format") != "bundle" {
		platforms = d.LivePlatforms(c.Request.Context()).Artifacts
	}
	writeInstallResponse(c, res, pins, platforms)
}

// consumeOutcomeStatus maps a consume outcome to an HTTP status and
// message; 200 means success.
func consumeOutcomeStatus(outcome string) (int, string) {
	switch outcome {
	case "success":
		return http.StatusOK, ""
	case "unknown_id", "invalid_secret":
		return http.StatusNotFound, "install token not found"
	case "expired":
		return http.StatusGone, "install token expired"
	case "revoked":
		return http.StatusGone, "install token revoked"
	case "already_consumed":
		return http.StatusGone, "install token already used"
	default:
		return http.StatusInternalServerError, "install failed"
	}
}

// writeInstallResponse renders the bundle, PowerShell or POSIX form.
func writeInstallResponse(c *gin.Context, res *enrollment.ConsumeResult, pins installPins, platforms []ManifestArtifact) {
	// Links made by earlier versions may hold any port.
	if err := link.CheckEndpoint(res.ServerEndpoint); err != nil {
		c.String(http.StatusBadRequest, "this install link has a bad server address (%s); make a new one", err)
		return
	}
	if c.Query("format") == "bundle" {
		bundle, err := installbundle.Encode(installbundle.Bundle{
			Server:    res.ServerEndpoint,
			PAT:       res.PATPlaintext,
			ServerKey: pins.ServerKey,
			TLSCAPEM:  pins.TLSCAPEM,
			ProjectID: res.ProjectID,
		})
		if err != nil {
			log.Error("distributor: encode install bundle: %s", err)
			c.String(http.StatusInternalServerError, "encode install bundle")
			return
		}
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.String(http.StatusOK, bundle)
		return
	}

	forceInsecureDownload := strings.EqualFold(c.Query("download_tls"), "insecure")
	if c.Query("os") == "windows" {
		script := renderInstallScriptPS1ForPlatforms(res, pins, c.Request.Host, forceInsecureDownload, platforms)
		// text/plain so the response stays inside `iwr | iex` happily;
		// PowerShell doesn't need a special MIME and treats anything
		// printable as script text.
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.String(http.StatusOK, script)
		return
	}

	script := renderInstallScriptForPlatforms(res, pins, c.Request.Host, forceInsecureDownload, platforms)
	c.Header("Content-Type", "text/x-shellscript; charset=utf-8")
	c.String(http.StatusOK, script)
}

// renderInstallScriptForPlatforms builds the POSIX script that downloads the
// agent for the host's system and runs it with the new token and the pinned
// server key. It only offers what platforms lists, or the release matrix when
// that is empty.
//
// It refuses a binary without the sha256 that the live manifest lists, which
// is embedded in the script. Keep it short enough to be read by whoever has to
// trust it.
// InstallScriptEndMarker is a trailing comment on the last line of the POSIX
// install script — the line that calls platypus_main. A downloader that
// captures the whole body (php, ruby) checks for it to tell a complete download
// from one cut short with only the last line missing: the function-wrap already
// stops a cut script from running when piped to a shell, but php and ruby read
// the whole body first and would otherwise exit 0 and look like success. It
// rides on the call line, not a line of its own, so the call stays last and a
// download cut short still loses the call (and the marker with it). It is a
// comment, so a shell ignores it.
const InstallScriptEndMarker = "#platypus-end"

func renderInstallScriptForPlatforms(r *enrollment.ConsumeResult, pins installPins, distributorHost string, forceInsecureDownload bool, platforms []ManifestArtifact) string {
	host, port := splitHostPort(r.ServerEndpoint)
	// The distributor base URL (scheme://host[:port]) the agent
	// binary is fetched from. Always HTTPS: either the server's own
	// listener or the TLS-terminating proxy in front of it.
	base := shellquote.Sh("https://" + distributorHost)
	lines := []string{
		"#!/bin/sh",
		"# Platypus agent bootstrap — generated by the server.",
		"# This script is for one-shot enrollment; the download token is",
		"# burnt on first successful hit.",
		// The whole script is one function that the last line calls. A
		// download cut short (a tool that returns a partial body, or a
		// closed connection) leaves the function unclosed or the call
		// missing, so the shell runs none of it rather than half.
		"platypus_main() {",
		"set -eu",
		"umask 077",
		"AGENT_HOST=" + shellquote.Sh(host),
		"AGENT_PORT=" + shellquote.Sh(port),
		"AGENT_TOKEN=" + shellquote.Sh(r.PATPlaintext),
		// The server's link key: the agent authenticates the server
		// by it end to end, whatever terminates TLS in between.
		"AGENT_SERVER_KEY=" + shellquote.Sh(pins.ServerKey),
		// Marks a bootstrap start: the agent keeps a copy of this
		// (verified) binary and persists an @reboot command for the
		// cron-reboot plugin that runs that local copy. Nothing is
		// downloaded at boot, and no install token is needed: after
		// enrollment the persisted identity authenticates.
		"PLATYPUS_ARTIFACT_BASE=" + shellquote.Sh("https://"+distributorHost),
		"export PLATYPUS_ARTIFACT_BASE",
	}
	if pins.TLSCAPEM != "" {
		// The CA behind the server's own TLS certificate. base64 so
		// the PEM's newlines survive the shell round trip; the agent
		// reads PLATYPUS_TLS_CA and adds it to the system roots.
		lines = append(lines,
			"PLATYPUS_TLS_CA="+shellquote.Sh(base64.StdEncoding.EncodeToString([]byte(pins.TLSCAPEM))),
			"export PLATYPUS_TLS_CA",
		)
	}
	lines = append(lines, posixPlatformDetectionLines(resolveSupportedTargets(platforms))...)
	lines = append(lines, posixTempDirSetup...)
	lines = append(lines,
		"CA_FILE=\"\"",
		"trap 'if [ -n \"$CA_FILE\" ] && [ -f \"$CA_FILE\" ]; then rm -f \"$CA_FILE\"; fi' EXIT",
	)
	lines = append(lines, posixTLSMode(pins, forceInsecureDownload)...)
	lines = append(lines, posixDownloadFunc...)
	lines = append(lines, posixChecksumLines(platforms)...)
	url := base + "/v1/artifacts/\"$OS\"/\"$ARCH\"/latest"
	lines = append(lines,
		"BIN=$(mktemp \"$TMP_DIR/platypus-agent-XXXXXX\")",
		// TLS_MODE=ca tries the server's CA first and falls back to
		// the system roots, so the same script works whether the
		// server serves its own certificate or sits behind a proxy
		// with a public one. Both are verified connections.
		"download_with_fallback "+url+" \"$BIN\" || { [ \"$TLS_MODE\" = ca ] && echo 'platypus: retrying the download with the system trust store' >&2 && TLS_MODE=system && download_with_fallback "+url+" \"$BIN\"; }",
		"verify_agent_sha256 \"$BIN\"",
		"chmod 700 \"$BIN\"",
		// An agent that does not know the option would ignore it.
		"if [ -n \"${PLATYPUS_LOOK_ONLY:-}\" ] && ! \"$BIN\" --help 2>&1 | grep -q PLATYPUS_LOOK_ONLY; then",
		"  echo 'platypus: this version of the agent cannot be set to look only; nothing was installed' >&2",
		"  rm -f \"$BIN\"; exit 1",
		"fi",
		// exec replaces the shell, so the EXIT trap would not run.
		"if [ -n \"$CA_FILE\" ]; then rm -f \"$CA_FILE\"; fi",
		// Give the agent its settings in the environment and not as arguments,
		// which keeps the PAT out of `ps`; the agent removes the variable
		// after reading it. --detach puts it into the background,
		// --self-delete removes this temporary file once it runs.
		"export PLATYPUS_SERVER=\"$AGENT_HOST:$AGENT_PORT\"",
		"export PLATYPUS_SERVER_KEY=\"$AGENT_SERVER_KEY\"",
		"export PLATYPUS_INSTALL_TOKEN=\"$AGENT_TOKEN\"",
		"exec \"$BIN\" --detach --self-delete",
	)
	// Close the function and call it: see platypus_main() above. The end marker
	// rides on the call line, so a download cut short loses the call and the
	// marker together — php and ruby then refuse the body rather than report a
	// silent success, and the call stays the last line for the shell.
	lines = append(lines, "}", "platypus_main \"$@\" "+InstallScriptEndMarker)
	return strings.Join(lines, "\n") + "\n"
}

// posixTempDirSetup picks a directory for the binary: $TMPDIR, /tmp, /var/tmp,
// then Termux's $PREFIX/tmp (Android has no usable /tmp) and $HOME. Never the
// current directory, which others may write to. Each one is tried with a real
// file, as a mount option or SELinux can refuse what the permissions allow.
var posixTempDirSetup = []string{
	"platypus_pick_tmp_dir() {",
	"  for _d in \"${TMPDIR:-}\" /tmp /var/tmp \"${PREFIX:+$PREFIX/tmp}\" \"${HOME:-}\"; do",
	"    [ -n \"$_d\" ] && [ -d \"$_d\" ] && [ -w \"$_d\" ] && [ -x \"$_d\" ] || continue",
	"    _probe=$(mktemp \"$_d/platypus-probe-XXXXXX\" 2>/dev/null) || continue",
	"    if printf '#!/bin/sh\\nexit 0\\n' >\"$_probe\" 2>/dev/null && chmod 700 \"$_probe\" 2>/dev/null && \"$_probe\" 2>/dev/null; then",
	"      rm -f \"$_probe\"",
	"      TMP_DIR=\"$_d\"",
	"      return 0",
	"    fi",
	"    rm -f \"$_probe\"",
	"  done",
	"  return 1",
	"}",
	"if ! platypus_pick_tmp_dir; then",
	"  echo 'platypus: no usable temporary directory; set TMPDIR' >&2",
	"  exit 1",
	"fi",
}

// posixTLSMode sets TLS_MODE for the binary download: "insecure"
// when the operator forced it, "ca" when the server serves a
// certificate from its own CA, otherwise "system" (system trust
// store, verified).
func posixTLSMode(pins installPins, forceInsecureDownload bool) []string {
	switch {
	case forceInsecureDownload:
		return []string{
			"echo 'warning: insecure download mode forced by install command selection; skipping TLS verification on agent download' >&2",
			"TLS_MODE=insecure",
		}
	case pins.TLSCAPEM != "":
		return []string{
			"CA_FILE=$(mktemp \"$TMP_DIR/platypus-ca-XXXXXX\")",
			// OpenBSD has no base64.
			"_d='base64 -d'; command -v base64 >/dev/null 2>&1 || _d='openssl base64 -d -A'",
			"printf '%s' \"$PLATYPUS_TLS_CA\" | $_d > \"$CA_FILE\"",
			"TLS_MODE=ca",
		}
	default:
		return []string{"TLS_MODE=system"}
	}
}

// posixChecksumLines sets WANT_SHA256 to the sha256 the manifest lists
// for the detected $OS/$ARCH and defines verify_agent_sha256, which
// deletes the downloaded file and exits unless its sha256 matches.
// Platforms the server listed no (valid) digest for get none, so the
// script refuses rather than run an unverified binary.
func posixChecksumLines(platforms []ManifestArtifact) []string {
	lines := []string{"WANT_SHA256=''", "case \"$OS/$ARCH\" in"}
	for _, a := range platforms {
		sum, ok := artifactSHA256(a)
		if !ok {
			continue
		}
		lines = append(lines, "  "+shellquote.Sh(a.OS+"/"+a.Arch)+") WANT_SHA256="+shellquote.Sh(sum)+" ;;")
	}
	lines = append(lines, "esac")
	return append(lines, posixVerifyFunc...)
}

// artifactSHA256 returns a's digest as lowercase hex when it is a
// well-formed sha256.
func artifactSHA256(a ManifestArtifact) (string, bool) {
	sum := strings.ToLower(strings.TrimSpace(a.SHA256))
	if len(sum) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(sum); err != nil {
		return "", false
	}
	return sum, true
}

// posixVerifyFunc hashes with whichever of sha256sum (GNU, busybox,
// Termux), shasum (macOS), sha256 (BSD) or openssl is present. They read stdin
// where they print the name: for some names a backslash precedes the hash.
var posixVerifyFunc = []string{
	"platypus_sha256() {",
	"  if command -v sha256sum >/dev/null 2>&1; then _s=$(sha256sum <\"$1\") || return 1",
	"  elif command -v shasum >/dev/null 2>&1; then _s=$(shasum -a 256 <\"$1\") || return 1",
	"  elif command -v sha256 >/dev/null 2>&1; then _s=$(sha256 -q \"$1\") || return 1",
	"  elif command -v openssl >/dev/null 2>&1; then _s=$(openssl dgst -sha256 -r <\"$1\") || return 1",
	"  else echo 'platypus: no sha256 tool found (sha256sum, shasum, sha256 or openssl)' >&2; return 1",
	"  fi",
	"  printf '%s\\n' \"${_s%% *}\" | tr 'A-F' 'a-f'",
	"}",
	"verify_agent_sha256() {",
	"  if [ -z \"$WANT_SHA256\" ]; then",
	"    echo \"platypus: the server lists no sha256 for $OS/$ARCH; refusing to run an unverified agent binary\" >&2",
	"    rm -f \"$1\"; exit 1",
	"  fi",
	"  _got=$(platypus_sha256 \"$1\" || true)",
	"  if [ \"$_got\" != \"$WANT_SHA256\" ]; then",
	"    echo \"platypus: sha256 mismatch for the downloaded agent (got ${_got:-none}, want $WANT_SHA256); not running it\" >&2",
	"    rm -f \"$1\"; exit 1",
	"  fi",
	"}",
}

// posixDownloadFunc fetches $1 to $2 with the first of curl, wget, python3,
// fetch (FreeBSD) and ftp (OpenBSD, NetBSD) that works. It tries on after a
// failure, as the curl of macOS cannot read some self-signed certificates.
// "$@" has the options, as the path of $CA_FILE may contain spaces.
var posixDownloadFunc = []string{
	"download_with_fallback() {",
	"  _url=$1",
	"  _out=$2",
	"  if command -v curl >/dev/null 2>&1; then",
	"    set -- -fsSL --tlsv1.2",
	"    [ \"$TLS_MODE\" = insecure ] && set -- \"$@\" -k",
	"    [ \"$TLS_MODE\" = ca ] && set -- \"$@\" --cacert \"$CA_FILE\"",
	// Less to download, where this curl can unpack it; the sha256 is that of
	// the unpacked file.
	"    curl -V 2>/dev/null | grep -q libz && set -- \"$@\" --compressed",
	// The host that the install command goes through. Only curl can.
	"    [ -n \"${PLATYPUS_ENROLL_THROUGH:-}\" ] && set -- \"$@\" --proxy-insecure --noproxy - -x \"$PLATYPUS_ENROLL_THROUGH\"",
	"    if curl \"$@\" \"$_url\" -o \"$_out\" 2>/dev/null; then return 0; fi",
	"    echo 'platypus: curl failed, trying wget...' >&2",
	"  fi",
	"  if command -v wget >/dev/null 2>&1; then",
	"    set -- -q",
	"    [ \"$TLS_MODE\" = insecure ] && set -- \"$@\" --no-check-certificate",
	"    [ \"$TLS_MODE\" = ca ] && set -- \"$@\" \"--ca-certificate=$CA_FILE\"",
	"    if wget \"$@\" \"$_url\" -O \"$_out\" 2>/dev/null; then return 0; fi",
	"    echo 'platypus: wget failed, trying python3...' >&2",
	"  fi",
	"  if command -v python3 >/dev/null 2>&1; then",
	"    if PLATYPUS_URL=\"$_url\" PLATYPUS_OUT=\"$_out\" PLATYPUS_TLS=\"$TLS_MODE\" PLATYPUS_CA=\"$CA_FILE\" python3 -c '\nimport os, ssl, sys, urllib.request\nmode=os.environ.get(\"PLATYPUS_TLS\",\"\")\nif mode==\"ca\":\n    ctx=ssl.create_default_context(cafile=os.environ[\"PLATYPUS_CA\"])\nelif mode==\"insecure\":\n    ctx=ssl._create_unverified_context()\nelse:\n    ctx=ssl.create_default_context()\nwith urllib.request.urlopen(os.environ[\"PLATYPUS_URL\"], context=ctx) as r, open(os.environ[\"PLATYPUS_OUT\"],\"wb\") as f:\n    while True:\n        b=r.read(65536)\n        if not b: break\n        f.write(b)\n' 2>/dev/null; then return 0; fi",
	"    echo 'platypus: python3 failed, trying fetch...' >&2",
	"  fi",
	"  if command -v fetch >/dev/null 2>&1; then",
	"    set -- -q",
	"    [ \"$TLS_MODE\" = insecure ] && set -- \"$@\" --no-verify-peer --no-verify-hostname",
	"    [ \"$TLS_MODE\" = ca ] && set -- \"$@\" \"--ca-cert=$CA_FILE\"",
	"    if fetch \"$@\" -o \"$_out\" \"$_url\" 2>/dev/null; then return 0; fi",
	"  fi",
	"  if [ \"$OS\" = openbsd ]; then",
	"    set -- -VM",
	"    [ \"$TLS_MODE\" = insecure ] && set -- \"$@\" -S dont",
	"    [ \"$TLS_MODE\" = ca ] && set -- \"$@\" -S \"cafile=$CA_FILE\"",
	"    if ftp \"$@\" -o \"$_out\" \"$_url\" 2>/dev/null; then return 0; fi",
	"  elif [ \"$OS\" = netbsd ]; then",
	"    set -- ftp -V",
	"    [ \"$TLS_MODE\" = insecure ] && set -- FTPSSLNOVERIFY=1 \"$@\"",
	"    [ \"$TLS_MODE\" = ca ] && set -- \"SSL_CERT_FILE=$CA_FILE\" \"$@\"",
	"    if env \"$@\" -o \"$_out\" \"$_url\" 2>/dev/null; then return 0; fi",
	"  fi",
	"  echo 'platypus: no working downloader (curl/wget/python3/fetch/ftp all missing or failed)' >&2",
	"  return 1",
	"}",
}

// splitHostPort divides "host:port". Returns (s, "") if malformed.
// We avoid net.SplitHostPort because it errors on IPv6 addresses the
// distributor sometimes sees; this shell script doesn't care about v6
// edge cases for P2.
func splitHostPort(endpoint string) (string, string) {
	idx := strings.LastIndexByte(endpoint, ':')
	if idx <= 0 || idx == len(endpoint)-1 {
		return endpoint, ""
	}
	return endpoint[:idx], endpoint[idx+1:]
}
