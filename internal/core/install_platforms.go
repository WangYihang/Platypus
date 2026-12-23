package core

import "strings"

// agentTarget is one (GOOS, GOARCH) pair published by the agent release
// matrix.
type agentTarget struct {
	OS   string
	Arch string
}

// canonicalAgentTargets mirrors the platypus-agent build matrix in
// .goreleaser.yaml (goos × goarch minus the ignore rules). Keep this in
// sync with .goreleaser.yaml; TestCanonicalAgentTargetsMatchGoreleaser
// pins the two together.
var canonicalAgentTargets = []agentTarget{
	// linux: every goarch in the matrix.
	{OS: "linux", Arch: "amd64"},
	{OS: "linux", Arch: "arm64"},
	{OS: "linux", Arch: "arm"},
	{OS: "linux", Arch: "386"},
	{OS: "linux", Arch: "riscv64"},
	{OS: "linux", Arch: "ppc64le"},
	{OS: "linux", Arch: "s390x"},
	{OS: "linux", Arch: "loong64"},
	{OS: "linux", Arch: "mips"},
	{OS: "linux", Arch: "mipsle"},
	{OS: "linux", Arch: "mips64"},
	{OS: "linux", Arch: "mips64le"},
	// darwin: Go only targets amd64 + arm64.
	{OS: "darwin", Arch: "amd64"},
	{OS: "darwin", Arch: "arm64"},
	// windows: amd64 + arm64 + 386 only.
	{OS: "windows", Arch: "amd64"},
	{OS: "windows", Arch: "arm64"},
	{OS: "windows", Arch: "386"},
	// freebsd: the three smoke-tested combos.
	{OS: "freebsd", Arch: "amd64"},
	{OS: "freebsd", Arch: "arm64"},
	{OS: "freebsd", Arch: "386"},
	// openbsd: amd64 + arm64 only.
	{OS: "openbsd", Arch: "amd64"},
	{OS: "openbsd", Arch: "arm64"},
	// netbsd: amd64 + arm64 only.
	{OS: "netbsd", Arch: "amd64"},
	{OS: "netbsd", Arch: "arm64"},
	// android: arm64 only (runs on stock Android and inside Termux).
	{OS: "android", Arch: "arm64"},
}

// unameOSAlias maps a lowercased `uname -s` value to its GOOS.
type unameOSAlias struct {
	Uname string
	GOOS  string
}

// unameOSAliases is the canonical OS detection table. The generated
// POSIX script's case statement is emitted from this slice.
var unameOSAliases = []unameOSAlias{
	{Uname: "linux", GOOS: "linux"},
	{Uname: "darwin", GOOS: "darwin"},
	{Uname: "freebsd", GOOS: "freebsd"},
	{Uname: "openbsd", GOOS: "openbsd"},
	{Uname: "netbsd", GOOS: "netbsd"},
	{Uname: "android", GOOS: "android"},
}

// unameArchAlias maps a `uname -m` value to its GOARCH.
type unameArchAlias struct {
	Uname  string
	GOARCH string
}

// unameArchAliases is the canonical architecture detection table. The
// generated POSIX script's case statement is emitted from this slice.
// MIPS aliases normalize the *el spelling to Go's *le arch names.
var unameArchAliases = []unameArchAlias{
	{Uname: "x86_64", GOARCH: "amd64"},
	{Uname: "amd64", GOARCH: "amd64"},
	{Uname: "aarch64", GOARCH: "arm64"},
	{Uname: "arm64", GOARCH: "arm64"},
	{Uname: "armv8l", GOARCH: "arm"},
	{Uname: "armv7l", GOARCH: "arm"},
	{Uname: "armv7a", GOARCH: "arm"},
	{Uname: "armv7", GOARCH: "arm"},
	{Uname: "armv6l", GOARCH: "arm"},
	{Uname: "armv6", GOARCH: "arm"},
	{Uname: "arm", GOARCH: "arm"},
	{Uname: "i686", GOARCH: "386"},
	{Uname: "i586", GOARCH: "386"},
	{Uname: "i486", GOARCH: "386"},
	{Uname: "i386", GOARCH: "386"},
	{Uname: "x86", GOARCH: "386"},
	{Uname: "386", GOARCH: "386"},
	{Uname: "riscv64", GOARCH: "riscv64"},
	{Uname: "ppc64le", GOARCH: "ppc64le"},
	{Uname: "s390x", GOARCH: "s390x"},
	{Uname: "loongarch64", GOARCH: "loong64"},
	{Uname: "loong64", GOARCH: "loong64"},
	{Uname: "mips", GOARCH: "mips"},
	{Uname: "mipsel", GOARCH: "mipsle"},
	{Uname: "mipsle", GOARCH: "mipsle"},
	{Uname: "mips64", GOARCH: "mips64"},
	{Uname: "mips64el", GOARCH: "mips64le"},
	{Uname: "mips64le", GOARCH: "mips64le"},
}

// windowsArchAlias maps a Windows PROCESSOR_ARCHITECTURE /
// PROCESSOR_ARCHITEW6432 value (uppercased) to its GOARCH.
type windowsArchAlias struct {
	Value  string
	GOARCH string
}

var windowsArchAliases = []windowsArchAlias{
	{Value: "AMD64", GOARCH: "amd64"},
	{Value: "ARM64", GOARCH: "arm64"},
	{Value: "X86", GOARCH: "386"},
}

// resolveSupportedTargets intersects the canonical matrix with the
// platforms the live release manifest pins. An unavailable/empty
// manifest means "not pinned" and falls back to the full canonical
// matrix, so install scripts keep working when the manifest cannot be
// read and let the distributor answer the request.
func resolveSupportedTargets(available []ManifestArtifact) []agentTarget {
	if len(available) == 0 {
		out := make([]agentTarget, len(canonicalAgentTargets))
		copy(out, canonicalAgentTargets)
		return out
	}
	have := make(map[agentTarget]struct{}, len(available))
	for _, a := range available {
		have[agentTarget{OS: a.OS, Arch: a.Arch}] = struct{}{}
	}
	out := make([]agentTarget, 0, len(canonicalAgentTargets))
	for _, t := range canonicalAgentTargets {
		if _, ok := have[t]; ok {
			out = append(out, t)
		}
	}
	return out
}

// formatTargetList renders targets as the space-separated os/arch list
// embedded in generated scripts' error messages and allowlists.
func formatTargetList(targets []agentTarget) string {
	parts := make([]string, len(targets))
	for i, t := range targets {
		parts[i] = t.OS + "/" + t.Arch
	}
	return strings.Join(parts, " ")
}

// posixPlatformDetectionLines emits the POSIX shell that detects the
// host OS/arch, prefers Android when the environment is Android
// (Termux or stock Android), and rejects combinations outside targets.
// Every alias comes from the canonical Go tables above.
func posixPlatformDetectionLines(targets []agentTarget) []string {
	lines := []string{
		"SUPPORTED_TARGETS=" + shellQuote(formatTargetList(targets)),
		"unsupported_platform() {",
		"  echo \"platypus: unsupported platform: $1\" >&2",
		"  echo \"platypus: supported targets: $SUPPORTED_TARGETS\" >&2",
		"  exit 1",
		"}",
		"OS_RAW=$(uname -s 2>/dev/null | tr '[:upper:]' '[:lower:]')",
		"ARCH_RAW=$(uname -m 2>/dev/null)",
		// Android detection runs before OS mapping: Android's uname -s
		// reports Linux, and we must select the android artifact rather
		// than fall back to linux first.
		"ANDROID=0",
		"case \"${PREFIX:-}\" in *com.termux*) ANDROID=1 ;; esac",
		"if [ -n \"${TERMUX_VERSION:-}\" ]; then ANDROID=1; fi",
		"if [ -n \"${ANDROID_ROOT:-}\" ] || [ -n \"${ANDROID_DATA:-}\" ]; then ANDROID=1; fi",
		"if [ \"$ANDROID\" = 0 ] && [ -x /system/bin/getprop ]; then",
		"  if [ -n \"$(/system/bin/getprop ro.build.version.release 2>/dev/null || true)\" ]; then ANDROID=1; fi",
		"fi",
		"if [ \"$ANDROID\" = 0 ] && command -v getprop >/dev/null 2>&1; then",
		"  if [ -n \"$(getprop ro.build.version.release 2>/dev/null || true)\" ]; then ANDROID=1; fi",
		"fi",
		"if [ \"$ANDROID\" = 0 ]; then",
		"  UNAME_O=$(uname -o 2>/dev/null | tr '[:upper:]' '[:lower:]' || true)",
		"  if [ \"$UNAME_O\" = android ]; then ANDROID=1; fi",
		"fi",
		"if [ \"$ANDROID\" = 0 ] && [ -d /system/bin ] && [ -f /system/build.prop ]; then ANDROID=1; fi",
		"if [ \"$ANDROID\" = 1 ]; then",
		"  OS=android",
		"else",
		"  case \"$OS_RAW\" in",
	}
	lines = append(lines, emitShellCases(osAliasPairs(unameOSAliases), "OS", "    ")...)
	lines = append(lines,
		"    *) unsupported_platform \"$OS_RAW/$ARCH_RAW\" ;;",
		"  esac",
		"fi",
		"case \"$ARCH_RAW\" in",
	)
	lines = append(lines, emitShellCases(archAliasPairs(unameArchAliases), "ARCH", "  ")...)
	lines = append(lines,
		// The arm build is for ARMv6: older processors stop with "Illegal instruction".
		"  armv[2-5]*) unsupported_platform \"$OS_RAW/$ARCH_RAW (the arm agent needs ARMv6 or newer)\" ;;",
		"  *) unsupported_platform \"$OS_RAW/$ARCH_RAW\" ;;",
		"esac",
		"case \" $SUPPORTED_TARGETS \" in",
		"  *\" $OS/$ARCH \"*) ;;",
		"  *) unsupported_platform \"$OS/$ARCH\" ;;",
		"esac",
	)
	return lines
}

// emitShellCases emits one shell `case` arm per distinct GOOS/GOARCH,
// grouping aliases that map to the same value (`x86_64|amd64) ARCH=amd64 ;;`).
// Pairs are grouped in first-seen order so the generated case statement is
// compact and deterministic.
func emitShellCases(pairs [][2]string, varName, indent string) []string {
	order := make([]string, 0, len(pairs))
	grouped := make(map[string][]string, len(pairs))
	for _, p := range pairs {
		alias, target := p[0], p[1]
		if _, ok := grouped[target]; !ok {
			order = append(order, target)
		}
		grouped[target] = append(grouped[target], alias)
	}
	lines := make([]string, 0, len(order))
	for _, target := range order {
		lines = append(lines, indent+strings.Join(grouped[target], "|")+") "+varName+"="+target+" ;;")
	}
	return lines
}

func osAliasPairs(aliases []unameOSAlias) [][2]string {
	out := make([][2]string, len(aliases))
	for i, a := range aliases {
		out[i] = [2]string{a.Uname, a.GOOS}
	}
	return out
}

func archAliasPairs(aliases []unameArchAlias) [][2]string {
	out := make([][2]string, len(aliases))
	for i, a := range aliases {
		out[i] = [2]string{a.Uname, a.GOARCH}
	}
	return out
}

// ps1PlatformDetectionLines emits the PowerShell arch detection and
// target allowlist check from the canonical tables.
func ps1PlatformDetectionLines(targets []agentTarget) []string {
	lines := []string{
		"$SupportedTargets = " + psQuote(formatTargetList(targets)),
		"$ProcArch = $env:PROCESSOR_ARCHITECTURE",
		"if ($env:PROCESSOR_ARCHITEW6432) { $ProcArch = $env:PROCESSOR_ARCHITEW6432 }",
		"switch (\"$ProcArch\".ToUpperInvariant()) {",
	}
	for _, a := range windowsArchAliases {
		lines = append(lines, "  '"+a.Value+"' { $Arch = '"+a.GOARCH+"' }")
	}
	lines = append(lines,
		"  default { Write-Error \"unsupported platform: windows/$ProcArch; supported targets: $SupportedTargets\"; exit 1 }",
		"}",
		"if (($SupportedTargets -split ' ') -notcontains \"windows/$Arch\") { Write-Error \"unsupported platform: windows/$Arch; supported targets: $SupportedTargets\"; exit 1 }",
	)
	return lines
}
