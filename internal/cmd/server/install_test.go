package server

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

func TestRenderUnit(t *testing.T) {
	defer func(v string) { version.Version = v }(version.Version)
	version.Version = "v2.1.0"
	unit, err := renderUnit(unitParams{Bin: "/opt/platypus-server", EtcDir: "/etc/platypus", ExternalAddr: "hub.example.com:443"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"/blob/v2.1.0/docs/quickstart.md\n",
		"ExecStart=/opt/platypus-server\n",
		"Environment=PLATYPUS_DATA_DIR=/var/lib/platypus\n",
		"LoadCredential=ca.kek:/etc/platypus/ca.kek\n",
		"Environment=PLATYPUS_CA_KEK_FILE=%d/ca.kek\n",
		"Environment=PLATYPUS_EXTERNAL_ADDR=hub.example.com:443\n",
		"EnvironmentFile=-/etc/platypus/platypus.env\n",
		"DynamicUser=yes\n",
		"StateDirectory=platypus\n",
		"WantedBy=multi-user.target\n",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit lacks %q:\n%s", want, unit)
		}
	}
	version.Version = version.DevVersion
	unit, _ = renderUnit(unitParams{Bin: "/b", EtcDir: "/e"})
	if !strings.Contains(unit, "/blob/main/docs/quickstart.md\n") {
		t.Error("a development build must lead to the docs of main")
	}
	if strings.Contains(unit, "PLATYPUS_EXTERNAL_ADDR") {
		t.Error("derived external address must not be pinned in the unit")
	}
	// The KEK must not be placed in the data dir by the unit.
	if strings.Contains(unit, "PLATYPUS_CA_KEK_GENERATE") {
		t.Error("unit asks the service to generate its KEK")
	}
}

func TestInstallPlatform(t *testing.T) {
	if err := checkInstallPlatform("linux"); err != nil {
		t.Errorf("linux: %v", err)
	}
	for _, goos := range []string{"darwin", "windows", "freebsd"} {
		if err := checkInstallPlatform(goos); !errors.Is(err, errNotLinux) || !strings.Contains(err.Error(), goos) {
			t.Errorf("%s: err = %v", goos, err)
		}
	}
}

func TestInstallDryRun(t *testing.T) {
	cfg := &config.Options{ExternalAddr: "hub.example.com:9443"}
	var out bytes.Buffer
	cmd := installCmd{DryRun: true, Bin: "/usr/local/bin/platypus-server", UnitDir: "/etc/systemd/system", EtcDir: "/etc/platypus"}
	if err := install(cfg, cmd, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"# /etc/systemd/system/platypus-server.service", "[Service]", "systemctl enable --now platypus-server.service"} {
		if !strings.Contains(s, want) {
			t.Errorf("dry run lacks %q:\n%s", want, s)
		}
	}
	cfg.ExternalAddr = "evil\nExecStartPre=/bin/sh:1"
	if err := install(cfg, cmd, &out); err == nil {
		t.Error("newline in --external-addr accepted into the unit")
	}
}

func TestEnsureKEK(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "etc")
	if err := ensureKEK(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ca.kek")
	first, _ := os.ReadFile(path)
	if len(strings.TrimSpace(string(first))) != 64 {
		t.Fatalf("KEK = %q", first)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}
	if err := ensureKEK(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); !bytes.Equal(first, again) {
		t.Error("existing KEK replaced")
	}
}

// The binary is written anew also when it is already in place, so its
// owner and mode are those of the install.
func TestInstallExecutable(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "bin", "platypus-server")
	src := filepath.Join(dir, "download")
	if err := os.WriteFile(src, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{src, dst} {
		if from == dst {
			if err := os.Chmod(dst, 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dst+".new", []byte("leftover"), 0o666); err != nil {
				t.Fatal(err)
			}
			if os.Geteuid() == 0 {
				for _, p := range []string{dst, dst + ".new"} {
					if err := os.Chown(p, 1234, 1234); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		if err := installExecutable(from, dst); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(dst); err != nil || string(data) != "v1" {
			t.Fatalf("contents = %q, %v", data, err)
		}
		st, err := os.Stat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
			t.Errorf("mode = %v, want 0755", st.Mode())
		}
		if uid := reflect.Indirect(reflect.ValueOf(st.Sys())).FieldByName("Uid"); uid.IsValid() && int(uid.Uint()) != os.Geteuid() {
			t.Errorf("owner = %d, want %d", uid.Uint(), os.Geteuid())
		}
	}
}
