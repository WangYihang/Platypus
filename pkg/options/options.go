// Package options is the command line of platypus-agent: a flag, else its
// variable, else the default. main.go adds what is stored on disk, such as the
// server's address after a restart.
package options

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/telemetry"
	"github.com/WangYihang/Platypus/internal/utils/secretfile"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Options is the parsed CLI surface used by main.go.
type Options struct {
	Token string
	// JoinKey is a key by which a new host joins by itself (#680), and
	// JoinKeyFile where to read one when it is needed.
	JoinKey     string
	JoinKeyFile string
	// Join is the command "join", which is not an ordinary start.
	Join bool

	RemoteHost string
	RemotePort int
	// LastServer is an address, HOST:PORT, to try after all others. Not an
	// option: the agent takes it from the key in a file.
	LastServer string
	DataDir    string

	// WithoutEffect are the options given that do nothing any more, as
	// "--peers", for the log.
	WithoutEffect []string

	// ServerKey is the server's Noise static public key the install
	// command pins (base64url). Empty on restarts.
	ServerKey string
	// TLSCAPEM is an optional extra CA bundle (PEM) trusted for the
	// outer HTTPS hop in addition to the system roots.
	TLSCAPEM []byte

	// MetricsListen is the agent's optional ops listener (Prometheus
	// /metrics, /livez). Empty = off. Loopback-only unless
	// MetricsAllowRemote.
	MetricsListen string

	// LogFormat is the local log format: "json" (default) or "text".
	LogFormat string

	// Profiling is the optional Pyroscope push (off when URL is
	// empty). Service / Version are filled in by the caller.
	Profiling telemetry.Profiling

	// Detach re-execs the agent in a new session (setsid) and lets
	// the original process exit, so the agent is reparented to init
	// and survives terminal close. Bootstrap scripts pass this.
	Detach bool
	// SelfDelete removes the temporary bootstrap binary after the
	// detached agent starts. Only files matching the bootstrap temp
	// path pattern are removed.
	SelfDelete bool
	// Service is "install" or "remove" to manage the Windows service
	// instead of running the agent.
	Service string

	// EnrollThrough is the managed host by which a new one enrolls that does
	// not reach the server itself, as https://join:TICKET@HOST:PORT.
	EnrollThrough string

	// NoForwarding refuses port forwarding through this host.
	NoForwarding bool
	// NoRelay refuses to carry the connections of other hosts.
	NoRelay bool
	// NoDirect refuses connections of the computers of users.
	NoDirect bool
}

// Env-var names exposed for tests / docs / install scripts.
const (
	EnvInstallToken     = "PLATYPUS_INSTALL_TOKEN"
	EnvInstallTokenFile = "PLATYPUS_INSTALL_TOKEN_FILE"
	EnvJoinKey          = "PLATYPUS_JOIN_KEY"
	EnvJoinKeyFile      = "PLATYPUS_JOIN_KEY_FILE"
	EnvServerAddr       = "PLATYPUS_SERVER"
	EnvDataDir          = "PLATYPUS_DATA_DIR"
	EnvServerKey        = "PLATYPUS_SERVER_KEY"
	EnvTLSCA            = "PLATYPUS_TLS_CA"
	EnvTLSCAFile        = "PLATYPUS_TLS_CA_FILE"
	EnvEnrollThrough    = "PLATYPUS_ENROLL_THROUGH"
	// EnvLookOnly, set to 1 in the install command, marks the host look only on
	// its first start (docs/design/look-only.md). It is not a flag: the mark is
	// then kept in a file and read on every start, so a restart or a new
	// install command without it does not lift it. There is no cli field for
	// it, on purpose; the agent reads this variable directly at startup.
	EnvLookOnly = "PLATYPUS_LOOK_ONLY"
)

var (
	ErrMissingToken  = errors.New("install token required")
	ErrMissingServer = errors.New("server address required")
)

type cli struct {
	Token string `name:"install-token" env:"PLATYPUS_INSTALL_TOKEN" placeholder:"TOKEN" help:"Install token (PAT) to redeem on first run; ignored after enrollment. May embed server as 'host:port@<token>', or be a 'pinst_' install bundle. Takes precedence over the positional alias." secret:"true"`

	// LegacyToken is the old form `platypus-agent <token>`. It has no env tag,
	// so that a stray argument, such as the argv[0] that Termux adds, does not
	// take precedence over PLATYPUS_INSTALL_TOKEN.
	LegacyToken string `arg:"" optional:"" name:"token" help:"Deprecated positional alias for --install-token; prefer --install-token or PLATYPUS_INSTALL_TOKEN. 'join', to join with the key that follows, or a join key itself." secret:"true"`

	JoinArg string `arg:"" optional:"" name:"key" help:"With 'join': the join key." secret:"true"`

	JoinKey string `name:"join-key" env:"PLATYPUS_JOIN_KEY" placeholder:"KEY" help:"Join key (pjoin_...) from the web UI: the agent finds a host of the project in its network, or the server, and joins by itself, as often as it takes. The same as 'platypus-agent join KEY'. Ignored after that." secret:"true"`

	JoinKeyFile string `name:"join-key-file" env:"PLATYPUS_JOIN_KEY_FILE" placeholder:"PATH" help:"Read the join key from this file, e.g. in an image. Not needed after the host has joined. Mutually exclusive with --join-key."`

	TokenFile string `name:"install-token-file" env:"PLATYPUS_INSTALL_TOKEN_FILE" placeholder:"PATH" help:"Read the install token from this file (trailing newline trimmed), e.g. a Docker or Kubernetes secret. Mutually exclusive with the positional token / PLATYPUS_INSTALL_TOKEN."`

	Server string `name:"server" env:"PLATYPUS_SERVER" placeholder:"HOST:PORT" help:"Server endpoint. Falls back to the embedded prefix in --install-token (when present) or persisted state."`

	ServerKey string `name:"server-key" env:"PLATYPUS_SERVER_KEY" placeholder:"KEY" help:"The server's link public key (base64url), as printed in the install command. Write --server-key=KEY: a key may start with a hyphen. Pinned at first enrollment: the agent only enrolls with, and links to, a server holding this key, whatever TLS proxy sits in between. Not needed after enrollment."`

	TLSCA string `name:"tls-ca" env:"PLATYPUS_TLS_CA" placeholder:"BASE64-PEM" help:"Extra CA certificate(s) for the HTTPS connection to the server, base64-encoded PEM, trusted in addition to the system roots. Only needed when the server (or a proxy in front of it) uses a private CA. Persisted at enrollment."`

	TLSCAFile string `name:"tls-ca-file" env:"PLATYPUS_TLS_CA_FILE" placeholder:"PATH" help:"Like --tls-ca, but read PEM from this file."`

	DataDir string `name:"data-dir" env:"PLATYPUS_DATA_DIR" placeholder:"PATH" help:"Persistent state root. Defaults to ~/.platypus/agent (or /var/lib/platypus when running as root)."`

	EnrollThrough string `name:"enroll-through" env:"PLATYPUS_ENROLL_THROUGH" placeholder:"URL" help:"Enroll through a managed host, where this one does not reach the server itself. Takes the address with a ticket from the install command. Ignored after enrollment." secret:"true"`

	Detach     bool `name:"detach" help:"Detach into the background after startup (setsid; reparented to init). Bootstrap scripts pass this automatically; default stays in the foreground."`
	SelfDelete bool `name:"self-delete" help:"Remove the temporary bootstrap binary after detaching. Only applies to bootstrap temp files named platypus-agent-*."`

	NoForwarding bool   `name:"no-forwarding" env:"PLATYPUS_AGENT_NO_FORWARDING" help:"Never forward ports through this host, whatever the server allows."`
	NoRelay      bool   `name:"no-relay" env:"PLATYPUS_AGENT_NO_RELAY" help:"Never connect other hosts to the server through this one, whatever the server allows. It may still use others itself."`
	NoDirect     bool   `name:"no-direct" env:"PLATYPUS_AGENT_NO_DIRECT" help:"Never let files go directly between this host and the computer of a user, whatever the server allows. They then go through the server."`
	Service      string `name:"service" enum:",install,remove" default:"" placeholder:"ACTION" help:"Windows only, as administrator. install: enroll like a first run, then run as the service platypus-agent, which starts with Windows; the identity of an agent that was started by hand (see --data-dir) is taken over. remove: delete the service and its data."`

	MetricsListen      string `name:"metrics-listen" env:"PLATYPUS_AGENT_METRICS_LISTEN" placeholder:"HOST:PORT" help:"Serve Prometheus /metrics, /livez and net/http/pprof (/debug/pprof/) on this address (plain HTTP). Off by default. Only a loopback address (127.0.0.1, [::1], localhost) is accepted unless --metrics-allow-remote is set."`
	MetricsAllowRemote bool   `name:"metrics-allow-remote" env:"PLATYPUS_AGENT_METRICS_ALLOW_REMOTE" help:"Allow --metrics-listen to bind a non-loopback address. The endpoint has no authentication; only use it on a trusted network."`

	LogFormat string `name:"log-format" env:"PLATYPUS_AGENT_LOG_FORMAT" default:"json" enum:"json,text" placeholder:"FORMAT" help:"Format of the agent's own log on stderr: json (one JSON object per line) or text. Forwarding to the server is unaffected; the server sets the forwarding level per project."`

	PyroscopeURL          string `name:"pyroscope-url" env:"PLATYPUS_AGENT_PYROSCOPE_URL" placeholder:"URL" help:"Push continuous profiles (CPU, heap, goroutines, mutex, block) to this Pyroscope endpoint, e.g. http://pyroscope:4040. Off by default. Tracing is opt-in through the standard OTEL_* variables."`
	PyroscopeUser         string `name:"pyroscope-user" env:"PLATYPUS_AGENT_PYROSCOPE_USER" placeholder:"USER" help:"HTTP basic-auth user for --pyroscope-url."`
	PyroscopePassword     string `name:"pyroscope-password" env:"PLATYPUS_AGENT_PYROSCOPE_PASSWORD" placeholder:"PASSWORD" help:"HTTP basic-auth password or API token for --pyroscope-url." secret:"true"`
	PyroscopePasswordFile string `name:"pyroscope-password-file" env:"PLATYPUS_AGENT_PYROSCOPE_PASSWORD_FILE" placeholder:"PATH" help:"Read --pyroscope-password from this file (trailing newline trimmed). Mutually exclusive with --pyroscope-password."`
	PyroscopeTenant       string `name:"pyroscope-tenant" env:"PLATYPUS_AGENT_PYROSCOPE_TENANT" placeholder:"ID" help:"Tenant id (X-Scope-OrgID) for a multi-tenant Pyroscope."`

	// The mesh of earlier versions is gone. One more release takes its
	// options, so that the start commands of existing hosts still work.
	OldMeshListen            string   `name:"mesh-listen" hidden:""`
	OldMeshDiscovery         bool     `name:"mesh-discovery" default:"true" negatable:"" hidden:""`
	OldMeshDiscoveryInterval int      `name:"mesh-discovery-interval" hidden:""`
	OldMeshAdvertise         []string `name:"mesh-advertise" hidden:""`
	OldMeshPeers             []string `name:"peers" hidden:""`

	Version kong.VersionFlag `short:"v" help:"Print version and exit."`
}

// CLIModel returns a zero agent CLI struct for documentation
// generators (see internal/utils/config.Markdown).
func CLIModel() any { return &cli{} }

// InitOptions parses os.Args and returns a populated Options. Kong
// prints its own usage on parse failure and exits; the only errors
// returned through here are the missing-token / missing-server cases
// main handles with a contextual message.
func InitOptions() (*Options, error) {
	return parseArgs(cleanArgv(os.Args))
}

// cleanArgv strips the duplicate executable path that Termux's
// termux-exec exec shim (and Android's linker path on some builds)
// injects as argv[1]. Without this, the positional install-token
// argument consumes the binary path and shadows the real token from
// PLATYPUS_INSTALL_TOKEN.
func cleanArgv(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	argv := args[1:]
	if len(argv) > 0 && args[0] != "" && argv[0] == args[0] {
		argv = argv[1:]
	}
	return argv
}

// withoutEffect returns the options of the old mesh that were given.
func withoutEffect(given *kong.Context) []string {
	var names []string
	for _, p := range given.Path {
		if p.Flag == nil || p.Flag.Name != "peers" && !strings.HasPrefix(p.Flag.Name, "mesh-") {
			continue
		}
		if name := "--" + p.Flag.Name; !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func parseArgs(argv []string) (*Options, error) {
	var c cli
	parser, err := kong.New(&c,
		kong.Name("platypus-agent"),
		kong.Description("Platypus managed-host agent. Run with an install token on first boot; subsequent runs reuse the persisted identity.\n\n"+
			EnvLookOnly+"=1 with the install token or join key sets the host to look only. 'platypus-agent look-only [on|off]' says or changes that later."),
		kong.Vars{"version": version.Version},
		kong.UsageOnError(),
	)
	if err != nil {
		return nil, fmt.Errorf("agent options: kong.New: %w", err)
	}
	given, err := parser.Parse(argv)
	if err != nil {
		return nil, err
	}

	join := c.LegacyToken == "join"
	if err := c.takeJoinKey(); err != nil {
		return nil, err
	}
	token, err := secretfile.Resolve("--install-token", tokenInput(&c), c.TokenFile)
	if err != nil {
		return nil, err
	}

	tlsCA, err := resolveTLSCA(c.TLSCA, c.TLSCAFile)
	if err != nil {
		return nil, err
	}

	if err := checkMetricsListen(c.MetricsListen, c.MetricsAllowRemote); err != nil {
		return nil, err
	}

	prof, err := c.profiling()
	if err != nil {
		return nil, err
	}

	opts := &Options{
		Token:         token,
		JoinKey:       strings.TrimSpace(c.JoinKey),
		JoinKeyFile:   c.JoinKeyFile,
		Join:          join,
		WithoutEffect: withoutEffect(given),
		ServerKey:     strings.TrimSpace(c.ServerKey),
		TLSCAPEM:      tlsCA,
		DataDir:       c.DataDir,
		Detach:        c.Detach,
		SelfDelete:    c.SelfDelete,
		NoForwarding:  c.NoForwarding,
		NoRelay:       c.NoRelay,
		NoDirect:      c.NoDirect,
		EnrollThrough: strings.TrimSpace(c.EnrollThrough),
		Service:       c.Service,
		MetricsListen: c.MetricsListen,
		LogFormat:     c.LogFormat,
		Profiling:     prof,
	}

	// --server takes precedence; --install-token's "host:port@..."
	// prefix fills the gap when --server isn't given. Lets a
	// copy-pasted token Just Work without an extra flag.
	if c.Server != "" {
		h, p, err := splitHostPort(c.Server)
		if err != nil {
			return opts, fmt.Errorf("--server: %w", err)
		}
		opts.RemoteHost, opts.RemotePort = h, p
	}
	if h, p, t, ok := splitTokenWithServer(opts.Token); ok {
		opts.Token = t
		if opts.RemoteHost == "" {
			opts.RemoteHost = h
			opts.RemotePort = p
		}
	}
	return opts, nil
}

// takeJoinKey moves the join key from the arguments, "join KEY" or KEY, to its
// option. With it there can be no install token.
func (c *cli) takeJoinKey() error {
	join := c.LegacyToken == "join"
	key := c.JoinArg
	switch {
	case join:
		c.LegacyToken = ""
	case key != "":
		return errors.New("unexpected second argument: write platypus-agent join KEY")
	case joinkey.Looks(c.LegacyToken):
		key, c.LegacyToken = c.LegacyToken, ""
	}
	if key != "" {
		c.JoinKey, c.JoinKeyFile = key, "" // the command line wins over the environment
	}
	has := c.JoinKey != "" || c.JoinKeyFile != ""
	switch {
	case join && !has:
		return errors.New("join needs a key: platypus-agent join KEY, or --join-key-file PATH")
	case c.JoinKey != "" && c.JoinKeyFile != "":
		return errors.New("--join-key and --join-key-file are mutually exclusive")
	case has && (tokenInput(c) != "" || c.TokenFile != ""):
		return errors.New("a host enrolls with a join key or an install token, not both")
	}
	return nil
}

// tokenInput picks the install-token value passed to secretfile.Resolve:
// --install-token / PLATYPUS_INSTALL_TOKEN (handled by kong on c.Token)
// first, then the deprecated positional alias.
func tokenInput(c *cli) string {
	if c.Token != "" {
		return c.Token
	}
	return c.LegacyToken
}

// profiling resolves and validates the Pyroscope push settings.
func (c *cli) profiling() (telemetry.Profiling, error) {
	pw, err := secretfile.Resolve("--pyroscope-password", c.PyroscopePassword, c.PyroscopePasswordFile)
	if err != nil {
		return telemetry.Profiling{}, err
	}
	p := telemetry.Profiling{
		URL: c.PyroscopeURL, User: c.PyroscopeUser, Password: pw, Tenant: c.PyroscopeTenant,
		URLSetting:  "--pyroscope-url (PLATYPUS_AGENT_PYROSCOPE_URL)",
		UserSetting: "--pyroscope-user (PLATYPUS_AGENT_PYROSCOPE_USER)",
		AuthSetting: "--pyroscope-password (PLATYPUS_AGENT_PYROSCOPE_PASSWORD or _FILE)",
	}
	return p, p.Validate()
}

// ErrMetricsRemote refuses a non-loopback --metrics-listen without
// --metrics-allow-remote.
var ErrMetricsRemote = errors.New("--metrics-listen must be a loopback address (127.0.0.1:PORT, [::1]:PORT or localhost:PORT); pass --metrics-allow-remote to bind another interface")

// checkMetricsListen validates --metrics-listen: empty (off), or a
// HOST:PORT that is loopback unless allowRemote.
func checkMetricsListen(addr string, allowRemote bool) error {
	if addr == "" {
		return nil
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("--metrics-listen %q: must be HOST:PORT", addr)
	}
	if !allowRemote && !ops.IsLoopback(addr) {
		return fmt.Errorf("--metrics-listen %q: %w", addr, ErrMetricsRemote)
	}
	return nil
}

// resolveTLSCA returns the PEM bytes of the extra outer-TLS CA from
// either the base64 value or the file (not both).
func resolveTLSCA(b64, path string) ([]byte, error) {
	switch {
	case b64 != "" && path != "":
		return nil, errors.New("--tls-ca and --tls-ca-file are mutually exclusive")
	case path != "":
		b, err := os.ReadFile(path) //nolint:gosec // operator-supplied path
		if err != nil {
			return nil, fmt.Errorf("--tls-ca-file: %w", err)
		}
		return b, nil
	case b64 != "":
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			return nil, fmt.Errorf("--tls-ca: not base64: %w", err)
		}
		return b, nil
	}
	return nil, nil
}

// splitTokenWithServer parses a "host:port@<token>" prefix off the
// token string. Returns ok=false when no @ is present, leaving the
// token unchanged. Lets the install dialog ship a single
// copy-pasteable string without an explicit --server flag.
func splitTokenWithServer(raw string) (host string, port int, token string, ok bool) {
	at := strings.Index(raw, "@")
	if at <= 0 {
		return "", 0, raw, false
	}
	hp := raw[:at]
	rest := raw[at+1:]
	h, p, err := splitHostPort(hp)
	if err != nil {
		return "", 0, raw, false
	}
	return h, p, rest, true
}

func splitHostPort(s string) (string, int, error) {
	i := strings.LastIndex(s, ":")
	if i <= 0 || i == len(s)-1 {
		return "", 0, fmt.Errorf("expected host:port, got %q", s)
	}
	port, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return "", 0, fmt.Errorf("port: %w", err)
	}
	return s[:i], port, nil
}
