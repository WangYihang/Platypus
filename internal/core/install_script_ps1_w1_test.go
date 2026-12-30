package core

import (
	"crypto/x509"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// W1: the Windows agent-download script, behind a carried CA, must be valid
// PowerShell. A stray brace or quote in the retry/restore block would only show
// up when a Windows host ran it, so parse the generated script with pwsh here,
// for the carried-CA shape (which has the retry) and the system-roots shape
// (which does not).
func TestPS1_W1_ScriptParses(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("no pwsh on this host")
	}
	const caPEM = "-----BEGIN CERTIFICATE-----\nMIIBtest\n-----END CERTIFICATE-----\n"
	for _, tc := range []struct {
		name string
		pins installPins
	}{
		{"carried-CA", installPins{ServerKey: testServerKey, TLSCAPEM: caPEM}},
		{"system-roots", installPins{ServerKey: testServerKey}},
	} {
		script := renderInstallScriptPS1(testConsume(), tc.pins, "distributor.example.com", false)
		parse := `$errs=$null;` +
			`[System.Management.Automation.Language.Parser]::ParseInput($env:SCRIPT,[ref]$null,[ref]$errs)|Out-Null;` +
			`if($errs -and $errs.Count){foreach($e in $errs){Write-Output $e.Message};exit 1}else{Write-Output OK}`
		cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", parse)
		cmd.Env = append(os.Environ(), "SCRIPT="+script)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "OK" {
			t.Errorf("%s: generated script does not parse as PowerShell: %v\n%s", tc.name, err, out)
		}
	}
}

// W1: the retry re-pins the certificate callback and, when done, leaves it as it
// was first found. On Windows PowerShell 5.1 the first try (the carried CA) can
// reject a proxy's public certificate; the script then restores the callback
// and falls back to the system roots. Invoke-WebRequest on PowerShell 7 (Linux,
// the floor here) does not honour the ServicePointManager callback, so the
// network leg of that flow stays a by-hand 5.1 check before release; what is
// exercised here, with the real class and real certificates, is the decision
// the callback makes before and after a re-pin, and that a restore puts the
// callback back exactly as found.
func TestPS1_W1_RepinAndRestore(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("no pwsh on this host")
	}
	caDER, caKey := makeTestCADER(t)
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	good := leafDER(t, caCert, caKey) // chains to caDER, not to otherDER
	otherDER, _ := makeTestCADER(t)
	b64 := base64.StdEncoding.EncodeToString

	// Pin the wrong CA first (a public certificate the carried CA does not
	// vouch for): the server's leaf is rejected. Restore, re-pin the right CA
	// (standing in for the fallback): the same leaf is now accepted. Restore
	// again and confirm the callback is back to the original.
	script := "Add-Type @'\n" + ps1ServerCAClass + "\n'@\n" +
		"$orig=[System.Net.ServicePointManager]::ServerCertificateValidationCallback\n" +
		"$leaf=[System.Security.Cryptography.X509Certificates.X509Certificate2]::new([Convert]::FromBase64String($env:GOOD_B64))\n" +
		"$chainErr=[System.Net.Security.SslPolicyErrors]::RemoteCertificateChainErrors\n" +
		"[PlatypusServerCA]::On([Convert]::FromBase64String($env:OTHER_B64))\n" +
		"$wrong=[System.Net.ServicePointManager]::ServerCertificateValidationCallback.Invoke($null,$leaf,$null,$chainErr)\n" +
		"[System.Net.ServicePointManager]::ServerCertificateValidationCallback=$orig\n" +
		"[PlatypusServerCA]::On([Convert]::FromBase64String($env:CA_B64))\n" +
		"$right=[System.Net.ServicePointManager]::ServerCertificateValidationCallback.Invoke($null,$leaf,$null,$chainErr)\n" +
		"[System.Net.ServicePointManager]::ServerCertificateValidationCallback=$orig\n" +
		"$restored=[System.Net.ServicePointManager]::ServerCertificateValidationCallback -eq $orig\n" +
		"Write-Output \"WRONG=$wrong RIGHT=$right RESTORED=$restored\"\n"
	cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "CA_B64="+b64(caDER), "OTHER_B64="+b64(otherDER), "GOOD_B64="+b64(good))
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pwsh: %v\n%s", err, got)
	}
	if want := "WRONG=False RIGHT=True RESTORED=True"; strings.TrimSpace(string(got)) != want {
		t.Fatalf("W1 re-pin/restore: got %q, want %q", strings.TrimSpace(string(got)), want)
	}
}
