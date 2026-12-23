package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/relay"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestInstallThrough(t *testing.T) {
	res := &enrollment.InstallArtifact{
		PlaintextDownloadToken: "dl_a.b", ServerEndpoint: "server:9443", ExpiresAt: time.Now().Add(5 * time.Minute),
		Through: &enrollment.InstallThrough{Ticket: "T", ExpiresAt: time.Now().Add(time.Hour), Gateways: []storage.RelayGateway{
			{HostID: "1", Hostname: "g", Addrs: []string{"10.0.0.1:7420", "[fd00::1]:7420"}},
		}},
	}
	l, until := installThrough(res)
	if len(l) != 2 || until == nil || l[1].Address != "[fd00::1]:7420" || !strings.Contains(l[1].Command, relay.ProxyURL(l[1].Address, "T")) {
		t.Fatalf("%+v", l)
	}
	if !until.Equal(res.ExpiresAt) {
		t.Errorf("until %s, but the link in it is good until %s", until, res.ExpiresAt)
	}
	for _, h := range l {
		if strings.Contains(h.Command, " -k") || strings.Contains(h.Command, "download_tls") {
			t.Errorf("does not check the server: %s", h.Command)
		}
	}
	res.TargetOS = "windows"
	if l, _ := installThrough(res); l != nil {
		t.Errorf("for Windows: %v", l)
	}
	if l, _ := installThrough(&enrollment.InstallArtifact{}); l != nil {
		t.Errorf("without a host to go through: %v", l)
	}
}

// The first curl gets the server's CA. If the server has another certificate,
// the second goes by the system's.
func TestRenderThrough_Runs(t *testing.T) {
	bin := t.TempDir()
	curl := `#!/bin/sh
echo "$@" >>"$OUT/calls"
while [ $# -gt 0 ]; do [ "$1" = --cacert ] && { cat "$2" >"$OUT/ca"; exit 60; }; shift; done
echo 'echo ran "$PLATYPUS_ENROLL_THROUGH"'
`
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(curl), 0o700); err != nil {
		t.Fatal(err)
	}
	ca := "-----BEGIN CERTIFICATE-----\nab+/=\n-----END CERTIFICATE-----\n"
	for _, pem := range []string{"", ca} {
		out := t.TempDir()
		cmd := exec.Command("sh", "-c", renderThrough("https://join:T@10.0.0.1:7420", "server:9443", "dl_a.b", pem))
		cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "OUT="+out)
		got, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(got)) != "ran https://join:T@10.0.0.1:7420" {
			t.Errorf("%s, %v", got, err)
		}
		if b, _ := os.ReadFile(filepath.Join(out, "ca")); string(b) != pem {
			t.Errorf("CA: %q", b)
		}
	}
}
