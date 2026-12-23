package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/vpn"
)

// forwardCmd forwards ports through a host (#491,
// docs/design/port-forwarding.md).
type forwardCmd struct {
	Local       []string `name:"local" short:"L" sep:"none" placeholder:"[BIND:]PORT:TARGET:PORT" help:"Listen on PORT of this machine and connect to TARGET:PORT from the host. Repeatable. The port asks for no password, and web pages that you visit can send requests to it too: end the command when you no longer need it, above all if the service asks for no password."`
	Socks       []string `name:"socks" short:"D" sep:"none" placeholder:"[BIND:]PORT" help:"Listen on PORT of this machine as a SOCKS5 proxy that connects from the host. Repeatable."`
	VPN         []string `name:"vpn" sep:"none" placeholder:"NETWORK" help:"Take the connections of this machine to NETWORK, such as 10.0.5.0/24, and make them from the host, as with a VPN. TCP only, without the names of that network. Repeatable. Needs root or administrator rights. Every user of this machine can use it."`
	Server      string   `required:"" env:"PLATYPUS_SERVER" help:"Server URL, e.g. https://platypus.example.com."`
	CA          string   `name:"ca" type:"existingfile" help:"PEM file of a CA to trust for the server's certificate, in addition to the system roots."`
	Host        string   `help:"Host to forward through, by ID or name. Needs an access token. Without it the command asks for a code from the web UI."`
	Project     string   `help:"ID of the host's project."`
	Token       string   `env:"PLATYPUS_TOKEN" help:"Personal access token (pat_...) with the scope tunnels:open; prefer the environment variable to the flag, which other users can see in the process list."`
	AllowRemote bool     `help:"Allow a BIND address that other machines can reach."`
	NoAuth      bool     `help:"Do not ask for a password at the SOCKS proxy: every user of this machine can then use it."`

	in          io.Reader // stdin, stdout and stderr; tests replace them
	out, errOut io.Writer
}

func (c *forwardCmd) Run(rc *runContext) error {
	in, out, errOut := cmp.Or[io.Reader](c.in, os.Stdin), cmp.Or[io.Writer](c.out, os.Stdout), cmp.Or[io.Writer](c.errOut, os.Stderr)
	specs, err := c.specs()
	if err != nil {
		return err
	}
	networks, err := c.networks()
	if err != nil {
		return err
	}
	api, err := c.client()
	if err != nil {
		return err
	}
	f := &forwarder{api: api, out: out, errOut: errOut}
	if !c.NoAuth {
		f.password = rand.Text()
	}
	defer f.close()
	if err := f.listen(rc, specs); err != nil {
		return err
	}
	if len(networks) > 0 {
		card, err := vpn.Open(networks)
		if err != nil {
			return err
		}
		defer card.Close()
		if err := f.use(card); err != nil {
			return err
		}
	}
	if c.Host == "" {
		if api.code, err = askCode(rc, in, errOut); err != nil {
			return err
		}
	}
	return f.run(rc)
}

// client returns how to reach the server. Without a host it needs a code.
func (c *forwardCmd) client() (*tunnelAPI, error) {
	switch {
	case (c.Host == "") != (c.Project == ""):
		return nil, errors.New("--host and --project go together")
	case c.Host != "" && c.Token == "":
		return nil, errors.New("--host needs an access token in PLATYPUS_TOKEN; without one, leave out --host and --project to use a code from the web UI")
	}
	server, err := serverURL(c.Server)
	if err != nil {
		return nil, err
	}
	client, err := httpClient(c.CA)
	if err != nil {
		return nil, err
	}
	mode := "ports"
	if len(c.Socks)+len(c.VPN) > 0 { // each connection names its target
		mode = "socks"
	}
	return &tunnelAPI{http: client, server: server, token: c.Token, project: c.Project, host: c.Host, mode: mode}, nil
}

// askCode reads a code of the web UI. It is no flag: other users can see
// those.
func askCode(ctx context.Context, in io.Reader, out io.Writer) (string, error) {
	_, _ = fmt.Fprint(out, "Code from the web UI: ")
	type answer struct {
		line string
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		line, err := bufio.NewReader(in).ReadString('\n')
		got <- answer{line, err}
	}()
	select {
	case <-ctx.Done():
		return "", errors.New("no code")
	case a := <-got:
		if code := strings.TrimSpace(a.line); code != "" {
			return code, nil
		}
		return "", errors.New("no code")
	}
}

// forwardSpec is one -L or -D: where to listen, and for -L where to.
type forwardSpec struct {
	bind   netip.AddrPort
	socks  bool
	host   string
	port   uint16
	origin string // as it was written
}

// specs reads -L and -D and refuses addresses that others can reach, unless
// that is wanted.
func (c *forwardCmd) specs() ([]forwardSpec, error) {
	var out []forwardSpec
	for _, s := range c.Local {
		spec, err := parseLocal(s)
		if err != nil {
			return nil, fmt.Errorf("-L %s: %w", s, err)
		}
		out = append(out, spec)
	}
	for _, s := range c.Socks {
		spec, err := parseSocks(s)
		if err != nil {
			return nil, fmt.Errorf("-D %s: %w", s, err)
		}
		out = append(out, spec)
	}
	if len(out)+len(c.VPN) == 0 {
		return nil, errors.New("nothing to forward: give -L, -D or --vpn")
	}
	for _, s := range out {
		switch {
		case s.local():
		case !c.AllowRemote:
			return nil, fmt.Errorf("%s: other machines can reach %s; add --allow-remote if they may", s.origin, s.bind.Addr())
		case s.socks && c.NoAuth:
			return nil, fmt.Errorf("%s: --no-auth is only for an address of this machine alone, such as 127.0.0.1", s.origin)
		}
	}
	return out, nil
}

// local reports whether only this machine can reach the address.
func (s forwardSpec) local() bool { return s.bind.Addr().Unmap().IsLoopback() }

func parseLocal(s string) (forwardSpec, error) {
	const want = "want [BIND:]PORT:TARGET:PORT, with an IPv6 address in brackets"
	parts := splitSpec(s)
	if len(parts) == 3 {
		parts = append([]string{""}, parts...)
	} else if len(parts) != 4 || parts[0] == "" {
		return forwardSpec{}, errors.New(want)
	}
	bind, err := parseBind(parts[0], parts[1])
	if err != nil {
		return forwardSpec{}, err
	}
	host, err := forward.NormalHost(parts[2])
	if err != nil {
		return forwardSpec{}, fmt.Errorf("target %q: %w", parts[2], err)
	}
	port, err := strconv.ParseUint(parts[3], 10, 16)
	if err != nil || port == 0 {
		return forwardSpec{}, fmt.Errorf("%q is no port", parts[3])
	}
	return forwardSpec{bind: bind, host: host, port: uint16(port), origin: "-L " + s}, nil
}

func parseSocks(s string) (forwardSpec, error) {
	parts := splitSpec(s)
	if len(parts) == 1 {
		parts = append([]string{""}, parts...)
	} else if len(parts) != 2 || parts[0] == "" {
		return forwardSpec{}, errors.New("want [BIND:]PORT, with an IPv6 address in brackets")
	}
	bind, err := parseBind(parts[0], parts[1])
	return forwardSpec{bind: bind, socks: true, origin: "-D " + s}, err
}

// parseBind reads an address to listen on. It takes no names: where one
// leads is not said here.
func parseBind(host, port string) (netip.AddrPort, error) {
	if host == "" || host == "localhost" {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("%q is no IP address to listen on", host)
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("%q is no port", port)
	}
	return netip.AddrPortFrom(ip, uint16(n)), nil
}

// splitSpec splits at the colons outside of brackets, and drops brackets
// around a part.
func splitSpec(s string) []string {
	var parts []string
	inside, start := false, 0
	add := func(p string) {
		if strings.HasPrefix(p, "[") && strings.HasSuffix(p, "]") {
			p = p[1 : len(p)-1]
		}
		parts = append(parts, p)
	}
	for i, r := range s {
		switch {
		case r == '[':
			inside = true
		case r == ']':
			inside = false
		case r == ':' && !inside:
			add(s[start:i])
			start = i + 1
		}
	}
	add(s[start:])
	return parts
}

// listen opens every listener before there is a tunnel: a port in use is an
// error, never another port.
func (f *forwarder) listen(ctx context.Context, specs []forwardSpec) error {
	for _, s := range specs {
		var lc net.ListenConfig
		l, err := lc.Listen(ctx, "tcp", s.bind.String())
		if err != nil {
			return fmt.Errorf("%s: %w", s.origin, err)
		}
		f.listeners = append(f.listeners, &forwardListener{Listener: l, forwardSpec: s})
		f.api.bind = append(f.api.bind, l.Addr().String())
	}
	return nil
}
