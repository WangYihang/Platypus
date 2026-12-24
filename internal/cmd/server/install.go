package server

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"

	"github.com/WangYihang/Platypus/internal/server"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

// installCmd is `platypus-server install`: it turns this one binary
// into a systemd service. The server options given alongside it
// (--external-addr, --listen, …) are not baked into the unit except
// --external-addr; everything else goes in the environment file.
type installCmd struct {
	DryRun  bool   `name:"dry-run" help:"Print the unit and the steps instead of doing them."`
	Bin     string `name:"bin" default:"/usr/local/bin/platypus-server" placeholder:"PATH" help:"Where the binary is installed (copied there; rewritten as root, mode 0755, when it already runs from it)."`
	UnitDir string `name:"unit-dir" default:"/etc/systemd/system" placeholder:"DIR" help:"Directory the unit file is written to."`
	EtcDir  string `name:"etc-dir" default:"/etc/platypus" placeholder:"DIR" help:"Holds the CA key-encryption-key (ca.kek, root-only, handed to the service as a systemd credential) and the optional platypus.env."`
	NoStart bool   `name:"no-start" help:"Write and enable the unit, but do not start it."`
}

// unitName is the systemd service name.
const unitName = "platypus-server.service"

// unitParams fills unitTemplate.
type unitParams struct {
	Bin          string
	EtcDir       string
	ExternalAddr string // empty: derived at startup
}

// DocsRef is where GitHub has the docs of this version.
func (unitParams) DocsRef() string {
	if version.IsRelease(version.Version) {
		return version.Version
	}
	return "main"
}

// The service runs as a transient user (DynamicUser) with its state in
// /var/lib/platypus. The KEK stays in EtcDir, readable by root only,
// and reaches the service as a credential, so the data directory never
// holds the key that unseals the CA private keys.
var unitTemplate = template.Must(template.New("unit").Parse(`# Written by platypus-server install.
[Unit]
Description=Platypus server
Documentation=https://github.com/WangYihang/Platypus/blob/{{.DocsRef}}/docs/quickstart.md
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart={{.Bin}}
Environment=PLATYPUS_DATA_DIR=/var/lib/platypus
LoadCredential=ca.kek:{{.EtcDir}}/ca.kek
Environment=PLATYPUS_CA_KEK_FILE=%d/ca.kek
{{- if .ExternalAddr}}
Environment=PLATYPUS_EXTERNAL_ADDR={{.ExternalAddr}}
{{- end}}
# Further settings (PLATYPUS_*), see docs/configuration.md.
EnvironmentFile=-{{.EtcDir}}/platypus.env
DynamicUser=yes
StateDirectory=platypus
StateDirectoryMode=0700
AmbientCapabilities=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
Restart=on-failure
RestartSec=5s
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
`))

// renderUnit returns the systemd unit for p.
func renderUnit(p unitParams) (string, error) {
	var b bytes.Buffer
	if err := unitTemplate.Execute(&b, p); err != nil {
		return "", err
	}
	return b.String(), nil
}

// errNotLinux is returned by install on systems without systemd.
var errNotLinux = errors.New("install sets up a systemd service and only works on Linux; elsewhere run platypus-server directly (see docs/quickstart.md) or use the container image")

func checkInstallPlatform(goos string) error {
	if goos != "linux" {
		return fmt.Errorf("%w (this is %s)", errNotLinux, goos)
	}
	return nil
}

// installStep is one action of the install, described for --dry-run.
type installStep struct {
	what string
	do   func() error
}

func runInstall(cfg *config.Options, cmd installCmd, out io.Writer) int {
	if err := install(cfg, cmd, out); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "platypus-server install:", err)
		return 1
	}
	return 0
}

func install(cfg *config.Options, cmd installCmd, out io.Writer) error {
	p := unitParams{Bin: cmd.Bin, EtcDir: strings.TrimRight(cmd.EtcDir, "/")}
	if !cfg.ExternalAddrDefaulted() {
		p.ExternalAddr = cfg.ExternalAddr
	}
	if strings.ContainsAny(p.ExternalAddr+p.Bin+p.EtcDir, " \t\r\n\"\\%$") {
		return errors.New("--external-addr, --bin and --etc-dir must not contain spaces, quotes, % or $")
	}
	unit, err := renderUnit(p)
	if err != nil {
		return err
	}
	steps := installSteps(cmd, p, unit)
	if cmd.DryRun {
		_, _ = fmt.Fprintf(out, "# %s\n%s\n# Steps:\n", filepath.Join(cmd.UnitDir, unitName), unit)
		for _, s := range steps {
			_, _ = fmt.Fprintln(out, "#  -", s.what)
		}
		return nil
	}
	if err := checkInstallPlatform(runtime.GOOS); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return errors.New("must run as root (sudo platypus-server install)")
	}
	for _, s := range steps {
		_, _ = fmt.Fprintln(out, "→", s.what)
		if err := s.do(); err != nil {
			return fmt.Errorf("%s: %w", s.what, err)
		}
	}
	_, _ = fmt.Fprintf(out, "\nInstalled. Logs: journalctl -u %s -f\nFirst admin: open %s and paste the secret from /var/lib/platypus/bootstrap.secret\n",
		unitName, server.BootstrapURL(cfg.ExternalAddr, ""))
	return nil
}

func installSteps(cmd installCmd, p unitParams, unit string) []installStep {
	unitPath := filepath.Join(cmd.UnitDir, unitName)
	steps := []installStep{
		{"copy this binary to " + p.Bin, func() error { return copySelf(p.Bin) }},
		{"create " + p.EtcDir + "/ca.kek (0600, kept if present)", func() error { return ensureKEK(p.EtcDir) }},
		{"write " + unitPath, func() error { return os.WriteFile(unitPath, []byte(unit), 0o644) }}, //nolint:gosec // G306: unit files are world-readable
		{"systemctl daemon-reload", func() error { return systemctl("daemon-reload") }},
	}
	if cmd.NoStart {
		return append(steps, installStep{"systemctl enable " + unitName, func() error { return systemctl("enable", unitName) }})
	}
	return append(steps, installStep{"systemctl enable --now " + unitName, func() error { return systemctl("enable", "--now", unitName) }})
}

// copySelf installs the running executable at dst. When it is dst
// already, it is still written anew, so that its owner and mode are those
// of the install.
func copySelf(dst string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return installExecutable(self, dst)
}

// installExecutable replaces dst with a copy of src that belongs to the
// current user (root, see install) and has mode 0755.
func installExecutable(src, dst string) error {
	data, err := os.ReadFile(src) //nolint:gosec // G304: our own executable
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // G301: a bin directory
		return err
	}
	// A leftover from an interrupted run would keep its owner and mode.
	tmp := dst + ".new"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.WriteFile(tmp, data, 0o755); err != nil { //nolint:gosec // G306: an executable
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil { //nolint:gosec // G302: an executable, whatever the umask
		return err
	}
	return os.Rename(tmp, dst)
}

// ensureKEK writes a fresh 32-byte hex KEK to <etcDir>/ca.kek unless
// one exists.
func ensureKEK(etcDir string) error {
	if err := os.MkdirAll(etcDir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(etcDir, "ca.kek")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(hex.EncodeToString(key)+"\n"), 0o600)
}

func systemctl(args ...string) error {
	c := exec.Command("systemctl", args...) //nolint:gosec // G204: fixed verbs
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}
