package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Windows PowerShell 5.1, behind a carried CA, must trust the server's
// certificate by that CA alone — as curl does with --cacert on Unix — and not
// also accept any certificate the system already trusts. Were the old
// `if (err == None) return true` still there, a public-authority certificate
// for the same name (SslPolicyErrors.None) would be accepted though it does not
// chain to the carried CA, so the carried CA would add no protection.
//
// PowerShell 7 on Linux is the floor; the ServicePointManager callback the
// class installs is invoked directly. The 5.1 run stays on the by-hand check
// before release.
func TestPS1_CarriedCA_TrustsCAAlone(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("no pwsh on this host")
	}
	caDER, caKey := makeTestCADER(t)
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	good := leafDER(t, caCert, caKey) // chains to the carried CA
	bad, _ := makeTestCADER(t)        // a different root, as a public CA is
	b64 := base64.StdEncoding.EncodeToString

	// $good arrives with a chain error (the carried CA is not a system root);
	// $bad is presented as system-trusted (err None), the case the fix closes.
	script := "Add-Type @'\n" + ps1ServerCAClass + "\n'@\n" +
		"[PlatypusServerCA]::On([Convert]::FromBase64String($env:CA_B64))\n" +
		"$cb=[System.Net.ServicePointManager]::ServerCertificateValidationCallback\n" +
		"$good=[System.Security.Cryptography.X509Certificates.X509Certificate2]::new([Convert]::FromBase64String($env:GOOD_B64))\n" +
		"$bad=[System.Security.Cryptography.X509Certificates.X509Certificate2]::new([Convert]::FromBase64String($env:BAD_B64))\n" +
		"$okGood=$cb.Invoke($null,$good,$null,[System.Net.Security.SslPolicyErrors]::RemoteCertificateChainErrors)\n" +
		"$okBad=$cb.Invoke($null,$bad,$null,[System.Net.Security.SslPolicyErrors]::None)\n" +
		"Write-Output \"GOOD=$okGood BAD=$okBad\"\n"
	cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "CA_B64="+b64(caDER), "GOOD_B64="+b64(good), "BAD_B64="+b64(bad))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pwsh: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "GOOD=True BAD=False" {
		t.Fatalf("carried CA not trusted alone: %q", got)
	}
}

// Neither CA snippet short-circuits on SslPolicyErrors.None: both require the
// carried CA in the chain, so the one-liner's class (not run above) is covered.
func TestPS1_CAClasses_NoSystemRootShortcut(t *testing.T) {
	for name, src := range map[string]string{"served": ps1ServerCAClass, "one-liner": ps1ServerCACmdSafe} {
		if strings.Contains(strings.ReplaceAll(src, " ", ""), "None)returntrue") {
			t.Errorf("%s class still accepts a system-trusted certificate without the carried CA", name)
		}
	}
}

func makeTestCADER(t *testing.T) ([]byte, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "Platypus Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der, key
}

func leafDER(t *testing.T, caCert *x509.Certificate, caKey *ecdsa.PrivateKey) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano() + 1), Subject: pkix.Name{CommonName: "host.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		DNSNames: []string{"host.example"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return der
}
