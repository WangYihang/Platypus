package core

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/app"
	"github.com/WangYihang/Platypus/internal/core/artifact"
)

// TestCanonicalAgentTargetsMatchGoreleaser keeps the Go matrix that
// drives bootstrap script detection in lockstep with the actual
// platypus-agent build matrices in both goreleaser configs.
func TestCanonicalAgentTargetsMatchGoreleaser(t *testing.T) {
	for _, path := range []string{"../../.goreleaser.yaml", "../../.goreleaser.dev.yaml"} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			checkCanonicalTargetsMatchGoreleaser(t, path)
		})
	}
}

type goreleaserAgentConfig struct {
	Builds []struct {
		ID     string   `yaml:"id"`
		GOOS   []string `yaml:"goos"`
		GOARCH []string `yaml:"goarch"`
		Ignore []struct {
			GOOS   string `yaml:"goos"`
			GOARCH string `yaml:"goarch"`
		} `yaml:"ignore"`
	} `yaml:"builds"`
}

func checkCanonicalTargetsMatchGoreleaser(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var cfg goreleaserAgentConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var build *struct {
		ID     string   `yaml:"id"`
		GOOS   []string `yaml:"goos"`
		GOARCH []string `yaml:"goarch"`
		Ignore []struct {
			GOOS   string `yaml:"goos"`
			GOARCH string `yaml:"goarch"`
		} `yaml:"ignore"`
	}
	for i := range cfg.Builds {
		if cfg.Builds[i].ID == "platypus-agent" {
			build = &cfg.Builds[i]
			break
		}
	}
	if build == nil {
		t.Fatalf("%s has no platypus-agent build", path)
	}
	ignored := make(map[agentTarget]bool)
	for _, ig := range build.Ignore {
		ignored[agentTarget{OS: ig.GOOS, Arch: ig.GOARCH}] = true
	}
	want := make(map[agentTarget]bool)
	for _, goos := range build.GOOS {
		for _, arch := range build.GOARCH {
			tgt := agentTarget{OS: goos, Arch: arch}
			if !ignored[tgt] {
				want[tgt] = true
			}
		}
	}
	got := make(map[agentTarget]bool, len(canonicalAgentTargets))
	for _, tgt := range canonicalAgentTargets {
		if got[tgt] {
			t.Errorf("duplicate canonical target %s/%s", tgt.OS, tgt.Arch)
		}
		got[tgt] = true
	}
	for tgt := range want {
		if !got[tgt] {
			t.Errorf("canonicalAgentTargets is missing %s/%s from %s", tgt.OS, tgt.Arch, path)
		}
	}
	for tgt := range got {
		if !want[tgt] {
			t.Errorf("canonicalAgentTargets has extra %s/%s not in %s", tgt.OS, tgt.Arch, path)
		}
	}
}

// TestReleasePublishPlatformsMatchCanonicalTargets keeps the shell
// publisher's default matrix in sync with the bootstrap allowlist, so
// every platform an install script can pick is actually published.
func TestReleasePublishPlatformsMatchCanonicalTargets(t *testing.T) {
	raw, err := os.ReadFile("../../scripts/release-publish.sh")
	if err != nil {
		t.Fatalf("read scripts/release-publish.sh: %v", err)
	}
	script := string(raw)
	const marker = `PLATFORMS="${PLATFORMS:-`
	start := strings.Index(script, marker)
	if start < 0 {
		t.Fatal("scripts/release-publish.sh has no default PLATFORMS assignment")
	}
	rest := script[start+len(marker):]
	end := strings.Index(rest, `}"`)
	if end < 0 {
		t.Fatal("scripts/release-publish.sh default PLATFORMS assignment is unterminated")
	}
	block := strings.ReplaceAll(rest[:end], "\\\n", " ")
	got := make(map[agentTarget]bool)
	for _, pair := range strings.Fields(block) {
		osName, arch, ok := strings.Cut(pair, "/")
		if !ok || osName == "" || arch == "" {
			t.Fatalf("invalid PLATFORMS entry %q", pair)
		}
		tgt := agentTarget{OS: osName, Arch: arch}
		if got[tgt] {
			t.Errorf("duplicate PLATFORMS entry %s", pair)
		}
		got[tgt] = true
	}
	want := make(map[agentTarget]bool, len(canonicalAgentTargets))
	for _, tgt := range canonicalAgentTargets {
		want[tgt] = true
		if !got[tgt] {
			t.Errorf("scripts/release-publish.sh default PLATFORMS is missing %s/%s", tgt.OS, tgt.Arch)
		}
	}
	for tgt := range got {
		if !want[tgt] {
			t.Errorf("scripts/release-publish.sh default PLATFORMS has extra %s/%s", tgt.OS, tgt.Arch)
		}
	}
}

func TestResolveSupportedTargets(t *testing.T) {
	all := resolveSupportedTargets(nil)
	if len(all) != len(canonicalAgentTargets) {
		t.Fatalf("nil manifest targets = %d, want %d", len(all), len(canonicalAgentTargets))
	}
	allEmpty := resolveSupportedTargets([]ManifestArtifact{})
	if len(allEmpty) != len(canonicalAgentTargets) {
		t.Fatalf("empty manifest targets = %d, want canonical fallback", len(allEmpty))
	}

	pinned := resolveSupportedTargets([]ManifestArtifact{
		{OS: "linux", Arch: "ptrace"},
		{OS: "linux", Arch: "amd64"},
		{OS: "android", Arch: "arm64"},
	})
	got := formatTargetList(pinned)
	want := "linux/amd64 android/arm64"
	if got != want {
		t.Fatalf("pinned targets = %q, want %q", got, want)
	}
}

func TestWindowsArchAliasesCoverMatrix(t *testing.T) {
	mapped := make(map[string]bool)
	for _, a := range windowsArchAliases {
		mapped[a.GOARCH] = true
	}
	for _, tgt := range canonicalAgentTargets {
		if tgt.OS == "windows" && !mapped[tgt.Arch] {
			t.Errorf("no Windows PROCESSOR_ARCHITECTURE mapping for %s", tgt.Arch)
		}
	}
}

func writeExecutable(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
}

// prepareFakeScriptEnv writes fake uname/getprop/curl commands so the
// generated shell script can run end-to-end without touching the
// network or executing a real agent binary. The fake curl writes a
// tiny agent stub that prints the URL it downloaded from and the args
// it was exec'd with.
// installFakeMktemp wraps the real mktemp so tests can make chosen
// candidate directories reject temp-file creation, simulating systems
// where permission bits look writable but mktemp/noexec still fails.
func installFakeMktemp(t *testing.T, binDir string, denyPrefixes ...string) {
	t.Helper()
	realMktemp, err := exec.LookPath("mktemp")
	if err != nil {
		t.Skip("mktemp not available")
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("case \"$1\" in\n")
	for _, prefix := range denyPrefixes {
		prefix = strings.TrimSuffix(prefix, "/") + "/platypus-"
		b.WriteString("  " + shellQuote(prefix) + "*) exit 1 ;;\n")
	}
	b.WriteString("esac\n")
	b.WriteString("exec " + shellQuote(realMktemp) + " \"$@\"\n")
	writeExecutable(t, binDir, "mktemp", b.String())
}

func prepareFakeScriptEnv(t *testing.T) string {
	t.Helper()
	binDir := t.TempDir()
	writeExecutable(t, binDir, "uname", `#!/bin/sh
case "$1" in
  -s) printf '%s\n' "${FAKE_UNAME_S:-Linux}" ;;
  -m) printf '%s\n' "${FAKE_UNAME_M:-x86_64}" ;;
  -o) printf '%s\n' "${FAKE_UNAME_O:-}" ;;
  *) printf '%s\n' "${FAKE_UNAME_S:-Linux}" ;;
esac
`)
	writeExecutable(t, binDir, "getprop", `#!/bin/sh
if [ -n "${FAKE_GETPROP_RELEASE:-}" ]; then
  printf '%s\n' "$FAKE_GETPROP_RELEASE"
  exit 0
fi
exit 1
`)
	// The fake agent the fake curl writes embeds its own temp path,
	// so its digest is not fixed; the fake sha256sum reports the one
	// the test manifest lists (testArtifactSHA) unless told otherwise.
	writeExecutable(t, binDir, "sha256sum", `#!/bin/sh
printf '%s  %s\n' "${FAKE_SHA256:-`+testArtifactSHA+`}" "$1"
`)
	writeExecutable(t, binDir, "curl", `#!/bin/sh
out=""
url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) shift; out="$1" ;;
    http://*|https://*) url="$1" ;;
  esac
  shift
done
[ -n "$out" ] && [ -n "$url" ] || exit 1
{
  printf '#!/bin/sh\n'
  printf 'echo "DOWNLOAD_URL=%s"\n' "$url"
  printf 'echo "DOWNLOAD_OUT=%s"\n' "$out"
  printf 'printf "AGENT_ARGS=%%s\\n" "$*"\n'
  printf 'printf "AGENT_ARG_COUNT=%%s\\n" "$#"\n'
  printf 'printf "AGENT_SERVER=%%s\\n" "$PLATYPUS_SERVER"\n'
  printf 'printf "AGENT_SERVER_KEY=%%s\\n" "$PLATYPUS_SERVER_KEY"\n'
  printf 'printf "AGENT_TOKEN=%%s\\n" "$PLATYPUS_INSTALL_TOKEN"\n'
} > "$out"
`)
	return binDir
}

func runGeneratedScript(t *testing.T, script, binDir string, env map[string]string) (string, error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX bootstrap script is not executable on Windows")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	path := filepath.Join(t.TempDir(), "bootstrap.sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	drop := map[string]bool{
		"PATH":                 true,
		"PREFIX":               true,
		"TMPDIR":               true,
		"HOME":                 true,
		"TERMUX_VERSION":       true,
		"ANDROID_ROOT":         true,
		"ANDROID_DATA":         true,
		"FAKE_UNAME_S":         true,
		"FAKE_UNAME_M":         true,
		"FAKE_UNAME_O":         true,
		"FAKE_GETPROP_RELEASE": true,
	}
	var fullEnv []string
	for _, kv := range os.Environ() {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		if drop[key] {
			continue
		}
		fullEnv = append(fullEnv, kv)
	}
	fullEnv = append(fullEnv, "PATH="+binDir+":"+os.Getenv("PATH"))
	for k, v := range env {
		fullEnv = append(fullEnv, k+"="+v)
	}
	cmd := exec.Command("sh", path)
	cmd.Env = fullEnv
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func downloadedURL(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "DOWNLOAD_URL=") {
			return strings.TrimPrefix(line, "DOWNLOAD_URL=")
		}
	}
	t.Fatalf("script output has no DOWNLOAD_URL:\n%s", out)
	return ""
}

func downloadedPath(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "DOWNLOAD_OUT=") {
			return strings.TrimPrefix(line, "DOWNLOAD_OUT=")
		}
	}
	t.Fatalf("script output has no DOWNLOAD_OUT:\n%s", out)
	return ""
}

// TestRenderInstallScript_PlatformMatrix executes the generated shell
// script with fake uname outputs for every non-Windows target in the
// release matrix and verifies it resolves to the expected artifact URL.
// Windows targets are covered by the PowerShell test below (the POSIX
// script is not the Windows bootstrap path).
func TestRenderInstallScript_PlatformMatrix(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	unameOS := map[string]string{
		"linux":   "Linux",
		"darwin":  "Darwin",
		"freebsd": "FreeBSD",
		"openbsd": "OpenBSD",
		"netbsd":  "NetBSD",
	}
	archUname := map[string]string{
		"amd64":    "x86_64",
		"arm64":    "aarch64",
		"arm":      "armv7l",
		"386":      "i686",
		"riscv64":  "riscv64",
		"ppc64le":  "ppc64le",
		"s390x":    "s390x",
		"loong64":  "loongarch64",
		"mips":     "mips",
		"mipsle":   "mipsel",
		"mips64":   "mips64",
		"mips64le": "mips64el",
	}
	for _, tgt := range canonicalAgentTargets {
		target := tgt
		if target.OS == "windows" {
			continue
		}
		t.Run(target.OS+"/"+target.Arch, func(t *testing.T) {
			env := map[string]string{
				"FAKE_UNAME_M": archUname[target.Arch],
			}
			runBinDir := binDir
			prefix := ""
			if target.OS == "android" {
				env["FAKE_UNAME_S"] = "Linux"
				prefix = filepath.Join(t.TempDir(), "com.termux", "files", "usr")
				if err := os.MkdirAll(filepath.Join(prefix, "tmp"), 0o755); err != nil {
					t.Fatalf("mkdir termux prefix: %v", err)
				}
				env["PREFIX"] = prefix
				env["TERMUX_VERSION"] = "0.118.1"
				env["TMPDIR"] = filepath.Join(t.TempDir(), "missing")
				runBinDir = prepareFakeScriptEnv(t)
				installFakeMktemp(t, runBinDir, "/tmp", "/var/tmp")
			} else {
				env["FAKE_UNAME_S"] = unameOS[target.OS]
			}
			out, err := runGeneratedScript(t, script, runBinDir, env)
			if err != nil {
				t.Fatalf("script failed: %v\n%s", err, out)
			}
			got := downloadedURL(t, out)
			want := "https://distributor.example.com/v1/artifacts/" + target.OS + "/" + target.Arch + "/latest"
			if got != want {
				t.Fatalf("DOWNLOAD_URL = %q, want %q\n%s", got, want, out)
			}
			if prefix != "" {
				if gotPath := downloadedPath(t, out); !strings.HasPrefix(gotPath, filepath.Join(prefix, "tmp")+string(filepath.Separator)) {
					t.Fatalf("Android bootstrap wrote binary to %q, want under %s/tmp", gotPath, prefix)
				}
			}
		})
	}
}

// TestRenderInstallScript_TempDirFallbacks covers hosts where /tmp is
// missing or not writable (notably Android/Termux, where $PREFIX/tmp
// is the writable location). TMPDIR wins when usable; otherwise the
// script falls back to $PREFIX/tmp before /tmp/$HOME/cwd. It also
// verifies a candidate whose actual mktemp call fails is skipped even
// when the directory permission bits look writable.
func TestRenderInstallScript_TempDirFallbacks(t *testing.T) {
	script := renderInstallScript(testConsume(), testPinsWithCA, "distributor.example.com", false)
	for _, want := range []string{
		"umask 077",
		`chmod 700 "$BIN"`,
		"platypus_pick_tmp_dir()",
		`for _d in "${TMPDIR:-}" /tmp /var/tmp "${PREFIX:+$PREFIX/tmp}" "${HOME:-}"; do`,
		`"$_probe" 2>/dev/null`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, `"${HOME:-}" .;`) {
		t.Fatalf("script must not fall back to current directory:\n%s", script)
	}
	prefix := filepath.Join(t.TempDir(), "usr")
	prefixTmp := filepath.Join(prefix, "tmp")
	if err := os.MkdirAll(prefixTmp, 0o755); err != nil {
		t.Fatalf("mkdir prefix tmp: %v", err)
	}
	home := t.TempDir()

	t.Run("TMPDIR preferred", func(t *testing.T) {
		binDir := prepareFakeScriptEnv(t)
		tmpDir := t.TempDir()
		out, err := runGeneratedScript(t, script, binDir, map[string]string{
			"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "x86_64",
			"TMPDIR": tmpDir, "PREFIX": prefix, "HOME": home,
		})
		if err != nil {
			t.Fatalf("script failed: %v\n%s", err, out)
		}
		if got := downloadedPath(t, out); !strings.HasPrefix(got, tmpDir+string(filepath.Separator)) {
			t.Fatalf("binary path = %q, want under TMPDIR %s", got, tmpDir)
		}
	})

	t.Run("PREFIX tmp fallback", func(t *testing.T) {
		binDir := prepareFakeScriptEnv(t)
		installFakeMktemp(t, binDir, "/tmp", "/var/tmp")
		out, err := runGeneratedScript(t, script, binDir, map[string]string{
			"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "x86_64",
			"TMPDIR": filepath.Join(t.TempDir(), "missing"), "PREFIX": prefix, "HOME": home,
		})
		if err != nil {
			t.Fatalf("script failed: %v\n%s", err, out)
		}
		if got := downloadedPath(t, out); !strings.HasPrefix(got, prefixTmp+string(filepath.Separator)) {
			t.Fatalf("binary path = %q, want under PREFIX/tmp %s", got, prefixTmp)
		}
	})

	t.Run("mktemp probe failure falls through", func(t *testing.T) {
		binDir := prepareFakeScriptEnv(t)
		badTmp := t.TempDir()
		installFakeMktemp(t, binDir, badTmp, "/tmp", "/var/tmp")
		out, err := runGeneratedScript(t, script, binDir, map[string]string{
			"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "x86_64",
			"TMPDIR": badTmp, "PREFIX": prefix, "HOME": home,
		})
		if err != nil {
			t.Fatalf("script failed: %v\n%s", err, out)
		}
		if got := downloadedPath(t, out); !strings.HasPrefix(got, prefixTmp+string(filepath.Separator)) {
			t.Fatalf("binary path = %q, want under PREFIX/tmp %s after denied mktemp", got, prefixTmp)
		}
	})
}

// TestRenderInstallScript_UnameArchAliases verifies every canonical
// uname -m alias maps to its GOARCH in the generated script.
func TestRenderInstallScript_UnameArchAliases(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	for _, alias := range unameArchAliases {
		alias := alias
		t.Run(alias.Uname, func(t *testing.T) {
			out, err := runGeneratedScript(t, script, binDir, map[string]string{
				"FAKE_UNAME_S": "Linux",
				"FAKE_UNAME_M": alias.Uname,
			})
			if err != nil {
				t.Fatalf("script failed: %v\n%s", err, out)
			}
			got := downloadedURL(t, out)
			want := "https://distributor.example.com/v1/artifacts/linux/" + alias.GOARCH + "/latest"
			if got != want {
				t.Fatalf("DOWNLOAD_URL = %q, want %q", got, want)
			}
		})
	}
}

// TestRenderInstallScript_AndroidDetection covers Termux and stock
// Android signals. Android's uname -s is Linux; the script must select
// android/arm64 directly rather than falling back to linux.
func TestRenderInstallScript_AndroidDetection(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	cases := []struct {
		name string
		env  map[string]string
	}{
		{
			name: "termux prefix",
			env: map[string]string{
				"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
				"PREFIX": "/data/data/com.termux/files/usr",
			},
		},
		{
			name: "termux version",
			env: map[string]string{
				"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
				"TERMUX_VERSION": "0.118.0",
			},
		},
		{
			name: "android root env",
			env: map[string]string{
				"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
				"ANDROID_ROOT": "/system",
			},
		},
		{
			name: "android data env",
			env: map[string]string{
				"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
				"ANDROID_DATA": "/data",
			},
		},
		{
			name: "getprop",
			env: map[string]string{
				"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
				"FAKE_GETPROP_RELEASE": "14",
			},
		},
		{
			name: "uname -o",
			env: map[string]string{
				"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
				"FAKE_UNAME_O": "Android",
			},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			out, err := runGeneratedScript(t, script, binDir, tc.env)
			if err != nil {
				t.Fatalf("script failed: %v\n%s", err, out)
			}
			got := downloadedURL(t, out)
			want := "https://distributor.example.com/v1/artifacts/android/arm64/latest"
			if got != want {
				t.Fatalf("DOWNLOAD_URL = %q, want %q\n%s", got, want, out)
			}
		})
	}
}

// TestRenderInstallScript_AndroidDoesNotFallBackToLinux pins the
// direct-selection rule: if the manifest lacks android/arm64, an
// Android host gets a clear unsupported error, not linux/arm64, and an
// Android x86_64 host does not pretend to be linux/amd64.
func TestRenderInstallScript_AndroidDoesNotFallBackToLinux(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScriptForPlatforms(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false,
		[]ManifestArtifact{{OS: "linux", Arch: "arm64"}})

	out, err := runGeneratedScript(t, script, binDir, map[string]string{
		"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
		"PREFIX": "/data/data/com.termux/files/usr",
	})
	if err == nil {
		t.Fatalf("expected android/arm64 to fail when manifest only has linux/arm64; output:\n%s", out)
	}
	if strings.Contains(out, "DOWNLOAD_URL=") {
		t.Fatalf("script fell back to a download on Android:\n%s", out)
	}
	for _, want := range []string{
		"unsupported platform: android/arm64",
		"supported targets: linux/arm64",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}

	full := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	out, err = runGeneratedScript(t, full, binDir, map[string]string{
		"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "x86_64",
		"PREFIX": "/data/data/com.termux/files/usr",
	})
	if err == nil {
		t.Fatalf("expected android/amd64 to be rejected; output:\n%s", out)
	}
	if !strings.Contains(out, "unsupported platform: android/amd64") {
		t.Errorf("output missing unsupported android/amd64:\n%s", out)
	}
}

func TestRenderInstallScript_UnsupportedPlatformError(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "unknown os",
			env:  map[string]string{"FAKE_UNAME_S": "SunOS", "FAKE_UNAME_M": "x86_64"},
			want: "unsupported platform: sunos/x86_64",
		},
		{
			name: "unknown arch",
			env:  map[string]string{"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "sparc64"},
			want: "unsupported platform: linux/sparc64",
		},
		{
			name: "unpublished combination",
			env:  map[string]string{"FAKE_UNAME_S": "Darwin", "FAKE_UNAME_M": "i686"},
			want: "unsupported platform: darwin/386",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			out, err := runGeneratedScript(t, script, binDir, tc.env)
			if err == nil {
				t.Fatalf("expected unsupported platform failure; output:\n%s", out)
			}
			if strings.Contains(out, "DOWNLOAD_URL=") {
				t.Fatalf("unsupported platform tried to download:\n%s", out)
			}
			for _, want := range []string{
				tc.want,
				"supported targets:",
				"linux/amd64",
				"linux/mipsle",
				"darwin/arm64",
				"android/arm64",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestRenderInstallScript_ManifestPinsTargets(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScriptForPlatforms(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false,
		[]ManifestArtifact{
			{OS: "linux", Arch: "amd64", SHA256: testArtifactSHA},
			{OS: "linux", Arch: "arm64", SHA256: testArtifactSHA},
		})
	if strings.Contains(script, "android/arm64") {
		t.Fatalf("manifest-pinned script still advertises android/arm64:\n%s", script)
	}
	if !strings.Contains(script, "SUPPORTED_TARGETS='linux/amd64 linux/arm64'") {
		t.Fatalf("script missing pinned SUPPORTED_TARGETS:\n%s", script)
	}

	out, err := runGeneratedScript(t, script, binDir, map[string]string{
		"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "aarch64",
	})
	if err != nil {
		t.Fatalf("pinned linux/arm64 failed: %v\n%s", err, out)
	}
	if got, want := downloadedURL(t, out), "https://distributor.example.com/v1/artifacts/linux/arm64/latest"; got != want {
		t.Fatalf("DOWNLOAD_URL = %q, want %q", got, want)
	}

	out, err = runGeneratedScript(t, script, binDir, map[string]string{
		"FAKE_UNAME_S": "Darwin", "FAKE_UNAME_M": "aarch64",
	})
	if err == nil {
		t.Fatalf("expected darwin/arm64 to fail against linux-only manifest; output:\n%s", out)
	}
	for _, want := range []string{
		"unsupported platform: darwin/arm64",
		"supported targets: linux/amd64 linux/arm64",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderInstallScriptPS1_PlatformDetection(t *testing.T) {
	script := renderInstallScriptPS1(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	wantTargets := formatTargetList(canonicalAgentTargets)
	if !strings.Contains(script, "$SupportedTargets = '"+wantTargets+"'") {
		t.Errorf("PS1 script missing canonical SupportedTargets\n%s", script)
	}
	for _, a := range windowsArchAliases {
		line := "  '" + a.Value + "' { $Arch = '" + a.GOARCH + "' }"
		if !strings.Contains(script, line) {
			t.Errorf("PS1 script missing arch mapping %q\n%s", line, script)
		}
	}
	for _, want := range []string{
		"$ProcArch = $env:PROCESSOR_ARCHITECTURE",
		"$env:PROCESSOR_ARCHITEW6432",
		"unsupported platform: windows/$ProcArch; supported targets: $SupportedTargets",
		"($SupportedTargets -split ' ') -notcontains \"windows/$Arch\"",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("PS1 script missing %q\n%s", want, script)
		}
	}
}

func TestRenderInstallScriptPS1_ManifestPinsTargets(t *testing.T) {
	script := renderInstallScriptPS1ForPlatforms(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false,
		[]ManifestArtifact{{OS: "linux", Arch: "amd64"}})
	if !strings.Contains(script, "$SupportedTargets = 'linux/amd64'") {
		t.Errorf("PS1 script not pinned to manifest targets\n%s", script)
	}
	if strings.Contains(script, "windows/arm64") || strings.Contains(script, "windows/amd64") || strings.Contains(script, "windows/386") {
		t.Errorf("PS1 script advertises windows targets absent from manifest\n%s", script)
	}
}

func TestDistributorInstallPlatforms(t *testing.T) {
	manifest, err := json.Marshal(Manifest{
		Version:   "v1",
		Channel:   "stable",
		Artifacts: []ManifestArtifact{{OS: "linux", Arch: "amd64"}, {OS: "android", Arch: "arm64"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	store := artifact.NewFSStore(fstest.MapFS{
		"manifest/stable.json": &fstest.MapFile{Data: manifest},
	})
	d := &Distributor{Store: store}
	got := d.installPlatforms(context.Background())
	if len(got) != 2 {
		t.Fatalf("installPlatforms len = %d, got %+v", len(got), got)
	}
	if formatTargetList(resolveSupportedTargets(got)) != "linux/amd64 android/arm64" {
		t.Fatalf("resolved pinned targets = %q", formatTargetList(resolveSupportedTargets(got)))
	}

	// Missing manifest / nil distributor-store fall back to nil
	// (unpinned), so scripts keep the canonical matrix.
	emptyStore := artifact.NewFSStore(fstest.MapFS{})
	if got := (&Distributor{Store: emptyStore}).installPlatforms(context.Background()); got != nil {
		t.Fatalf("missing manifest installPlatforms = %+v, want nil", got)
	}
	var nilD *Distributor
	if got := nilD.installPlatforms(context.Background()); got != nil {
		t.Fatalf("nil distributor installPlatforms = %+v, want nil", got)
	}
	if got := (&Distributor{}).installPlatforms(context.Background()); got != nil {
		t.Fatalf("nil store installPlatforms = %+v, want nil", got)
	}

	oldCtx := Ctx
	Ctx = app.New(nil)
	Ctx.Distributor = d
	t.Cleanup(func() { Ctx = oldCtx })
	if gotD := distributorFromContext(); gotD != d {
		t.Fatalf("distributorFromContext() = %p, want %p", gotD, d)
	}
}

// The arm build is for ARMv6. An older processor is told so before anything is
// downloaded.
func TestRenderInstallScript_RefusesOldARM(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	for _, machine := range []string{"armv5tel", "armv5tejl", "armv4l"} {
		out, err := runGeneratedScript(t, script, binDir, map[string]string{"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": machine})
		if err == nil || strings.Contains(out, "DOWNLOAD_URL=") {
			t.Errorf("%s is not refused:\n%s", machine, out)
		}
		if want := "unsupported platform: linux/" + machine + " (the arm agent needs ARMv6 or newer)"; !strings.Contains(out, want) {
			t.Errorf("%s: output missing %q:\n%s", machine, want, out)
		}
	}
}
