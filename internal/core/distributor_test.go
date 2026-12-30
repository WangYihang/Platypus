package core

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/enrollment"
)

const testServerKey = "c2VydmVyLWtleS1zZXJ2ZXIta2V5LXNlcnZlci1rZXk"

var testPinsWithCA = installPins{
	ServerKey: testServerKey,
	TLSCAPEM:  "-----BEGIN CERTIFICATE-----\nfake\n-----END CERTIFICATE-----\n",
}

func testConsume() *enrollment.ConsumeResult {
	return &enrollment.ConsumeResult{
		ServerEndpoint: "agent.example.com:13337",
		PATPlaintext:   "plt_id.secret",
	}
}

// The script must hand the agent the pinned server key: it is what
// authenticates the server, end to end through any TLS proxy.
func TestRenderInstallScript_PinsServerKey(t *testing.T) {
	got := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	if !strings.Contains(got, "AGENT_SERVER_KEY='"+testServerKey+"'") {
		t.Errorf("script does not embed the server key\n%s", got)
	}
	for _, want := range []string{
		`export PLATYPUS_SERVER="$AGENT_HOST:$AGENT_PORT"`,
		`export PLATYPUS_SERVER_KEY="$AGENT_SERVER_KEY"`,
		`export PLATYPUS_INSTALL_TOKEN="$AGENT_TOKEN"`,
		`exec "$BIN" --detach --self-delete`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("script missing %q\n%s", want, got)
		}
	}
	if strings.Contains(got, `exec "$BIN" --server`) || strings.Contains(got, `exec "$BIN" "$AGENT_TOKEN"`) {
		t.Errorf("script passes bootstrap values on the agent argv\n%s", got)
	}
	if strings.Contains(got, "PLATYPUS_PROJECT_CA") {
		t.Errorf("script still references the retired PLATYPUS_PROJECT_CA\n%s", got)
	}
}

func TestRenderInstallScript_BootstrapViaEnv(t *testing.T) {
	binDir := prepareFakeScriptEnv(t)
	script := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	out, err := runGeneratedScript(t, script, binDir, map[string]string{
		"FAKE_UNAME_S": "Linux", "FAKE_UNAME_M": "x86_64",
	})
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	for _, want := range []string{
		"AGENT_ARGS=--detach --self-delete",
		"AGENT_SERVER=agent.example.com:13337",
		"AGENT_SERVER_KEY=" + testServerKey,
		"AGENT_TOKEN=plt_id.secret",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stub output missing %q\n%s", want, out)
		}
	}
}

// With the server's own CA, the download verifies against it (and
// falls back to the system roots, still verified); the agent gets the
// CA through PLATYPUS_TLS_CA.
func TestRenderInstallScript_ServerCA(t *testing.T) {
	got := renderInstallScript(testConsume(), testPinsWithCA, "distributor.example.com", false)

	if strings.Contains(got, "curl -fsSLk ") || strings.Contains(got, "TLS_MODE=insecure") {
		t.Errorf("script skips TLS verification\n%s", got)
	}
	for _, want := range []string{"PLATYPUS_TLS_CA=", "export PLATYPUS_TLS_CA", `--cacert "$CA_FILE"`, "base64 -d", "openssl base64 -d -A", "TLS_MODE=ca", "TLS_MODE=system"} {
		if !strings.Contains(got, want) {
			t.Errorf("script missing %q\n%s", want, got)
		}
	}
}

// Without a server CA (public certificate on the server or the proxy
// in front of it) the download uses the system trust store — verified,
// not skipped, and no longer refused.
func TestRenderInstallScript_SystemTrustByDefault(t *testing.T) {
	got := renderInstallScript(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	if !strings.Contains(got, "TLS_MODE=system") {
		t.Errorf("script does not default to the system trust store\n%s", got)
	}
	if strings.Contains(got, "PLATYPUS_TLS_CA=") || strings.Contains(got, "TLS_MODE=insecure") {
		t.Errorf("unexpected CA / insecure mode\n%s", got)
	}
}

func TestRenderInstallScriptPS1_ServerCA(t *testing.T) {
	got := renderInstallScriptPS1(testConsume(), testPinsWithCA, "distributor.example.com", false)

	for _, want := range []string{
		"$env:PLATYPUS_TLS_CA = ",
		"$ProgressPreference = 'SilentlyContinue'",
		"X509Certificate2",
		"ServerCertificateValidationCallback",
		// Trust the carried CA alone: require the CA in the built chain, and do
		// not short-circuit on a system-trusted certificate (SslPolicyErrors.None).
		"e.Certificate.Thumbprint == ca.Thumbprint",
		"SslPolicyErrors.RemoteCertificateNameMismatch) != 0) return false",
		"[PlatypusServerCA]::On([Convert]::FromBase64String($env:PLATYPUS_TLS_CA))",
		"$AgentToken = '",
		"$AgentServerKey = '" + testServerKey + "'",
		"$env:PLATYPUS_INSTALL_TOKEN = $AgentToken\r\n",
		`"--server-key=$AgentServerKey" } finally { Remove-Item Env:PLATYPUS_INSTALL_TOKEN`,
		"/v1/artifacts/windows/$Arch/latest",
		// Windows PowerShell 5.1 defaults to TLS 1.0, which the
		// ingress listener rejects.
		"[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("PS1 script missing %q\n%s", want, got)
		}
	}
}

func TestRenderInstallScriptPS1_SystemTrustByDefault(t *testing.T) {
	got := renderInstallScriptPS1(testConsume(), installPins{ServerKey: testServerKey}, "distributor.example.com", false)
	if strings.Contains(got, "ServerCertificateValidationCallback") {
		t.Errorf("PS1 script overrides certificate validation without a server CA\n%s", got)
	}
	if !strings.Contains(got, `"--server-key=$AgentServerKey" }`) {
		t.Errorf("PS1 script does not pass --server-key\n%s", got)
	}
}

// The script tries curl, wget, python3, fetch and ftp until one works: the
// curl of macOS cannot read some self-signed certificates.
func TestRenderInstallScript_DownloadCascade(t *testing.T) {
	got := renderInstallScript(testConsume(), testPinsWithCA, "distributor.example.com", false)

	// The download_with_fallback shell function must be present and
	// must call download_with_fallback for the binary fetch.
	if !strings.Contains(got, "download_with_fallback() {") {
		t.Fatalf("script missing download_with_fallback function:\n%s", got)
	}
	if !strings.Contains(got, "download_with_fallback "+
		"'https://distributor.example.com'/v1/artifacts/\"$OS\"/\"$ARCH\"/latest \"$BIN\"") {
		t.Errorf("script does not invoke download_with_fallback for the binary download:\n%s", got)
	}

	// The cascade order matters: curl is the lowest-friction default
	// (most hosts have it), wget is the most common fallback, python3
	// works whenever both are missing or broken on TLS, and fetch
	// and ftp are all a new BSD has. Verify they appear in that order.
	probes := []string{
		"command -v curl",
		"command -v wget",
		"command -v python3",
		"command -v fetch",
		`"$OS" = openbsd`,
		`"$OS" = netbsd`,
	}
	prev := -1
	for _, p := range probes {
		idx := strings.Index(got, p)
		if idx < 0 {
			t.Errorf("cascade missing probe %q\n%s", p, got)
			continue
		}
		if idx <= prev {
			t.Errorf("cascade order broken: %q appears at %d, expected after %d", p, idx, prev)
		}
		prev = idx
	}

	// Every branch must honour TLS_MODE so the CA-pin survives the
	// fallback. Spot-check the per-tool flag mapping.
	for _, want := range []string{
		`--cacert "$CA_FILE"`,
		`--ca-certificate=$CA_FILE`,
		`ssl.create_default_context(cafile=`,
		`--ca-cert=$CA_FILE`,
		`-S "cafile=$CA_FILE"`,
		`SSL_CERT_FILE=$CA_FILE`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("cascade missing CA-pin flag for one downloader: %q\n%s", want, got)
		}
	}
}

func TestRenderInstallScript_ForceInsecureDownload(t *testing.T) {
	got := renderInstallScript(testConsume(), testPinsWithCA, "distributor.example.com", true)
	if !strings.Contains(got, "TLS_MODE=insecure") {
		t.Fatalf("script should force insecure TLS mode when download_tls=insecure\n%s", got)
	}
	if strings.Contains(got, "TLS_MODE=ca") {
		t.Fatalf("script should not switch to CA mode when force-insecure is enabled\n%s", got)
	}
}

// Without certificate checks the PowerShell script accepts any, and does not
// fall back to BITS, which ignores that and would replace the error with a
// misleading one.
func TestRenderInstallScriptPS1_ForceInsecureDownload(t *testing.T) {
	got := renderInstallScriptPS1(testConsume(), testPinsWithCA, "distributor.example.com", true)
	if !strings.Contains(got, PS1AcceptAnyCert) || !strings.Contains(got, "['Invoke-WebRequest:SkipCertificateCheck'] = $true") {
		t.Fatalf("PS1 script should accept any certificate when download_tls=insecure\n%s", got)
	}
	if strings.Contains(got, "PlatypusServerCA") {
		t.Fatalf("PS1 script should not install CA-pinning callback in force-insecure mode\n%s", got)
	}
	if strings.Contains(got, "Start-BitsTransfer") {
		t.Fatalf("PS1 script should not fall back to BITS in force-insecure mode (BITS ignores the SPM callback)\n%s", got)
	}
}

// A script block as certificate callback fails on Windows: .NET calls it
// on a thread without a PowerShell runspace.
func TestRenderInstallScriptPS1_NoScriptBlockCallback(t *testing.T) {
	for _, insecure := range []bool{true, false} {
		got := strings.ReplaceAll(renderInstallScriptPS1(testConsume(), testPinsWithCA, "distributor.example.com", insecure), " ", "")
		if strings.Contains(got, "ServerCertificateValidationCallback={") {
			t.Errorf("insecure=%v: certificate callback is a script block\n%s", insecure, got)
		}
	}
}

// An administrator gets a service. What anybody else gets is the agent's to
// say: it may refuse to start.
func TestRenderInstallScriptPS1_Service(t *testing.T) {
	got := renderInstallScriptPS1(testConsume(), testPinsWithCA, "distributor.example.com", false)
	for _, want := range []string{
		"::Administrator)) { $Service = '--service', 'install' }",
		"& $Bin @Service --server ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("script lacks %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "not started as administrator") {
		t.Errorf("the script says how the agent runs before it does\n%s", got)
	}
}

// Whatever the values hold, they stay strings of the script.
func TestRenderInstallScript_Quotes(t *testing.T) {
	odd := &enrollment.ConsumeResult{ServerEndpoint: "a;b:443\u2019; x; '", PATPlaintext: "$(x)"}
	const host = "d;x&\u2018'"
	sh := renderInstallScript(odd, testPinsWithCA, host, false)
	ps := renderInstallScriptPS1(odd, testPinsWithCA, host, false)
	for _, c := range []struct{ script, want string }{
		{sh, "\nAGENT_HOST='a;b'\n"},
		{sh, "\nAGENT_PORT='443\u2019; x; '\\'''\n"},
		{sh, "\nAGENT_TOKEN='$(x)'\n"},
		{sh, "\ndownload_with_fallback 'https://d;x&\u2018'\\'''/v1/artifacts/\"$OS\""},
		{ps, "\n$AgentHost = 'a;b'\r\n"},
		{ps, "\n$AgentPort = '443\u2019\u2019; x; '''\r\n"},
		{ps, "\n$AgentToken = '$(x)'\r\n"},
		{ps, "\n$DistBase  = 'https://d;x&\u2018\u2018'''\r\n"},
	} {
		if !strings.Contains(c.script, c.want) {
			t.Errorf("no %q in\n%s", c.want, c.script)
		}
	}
}
