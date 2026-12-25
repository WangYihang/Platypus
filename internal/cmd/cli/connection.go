package cli

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	"github.com/WangYihang/Platypus/pkg/version"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

var userAgent = "platypus-cli/" + version.Version

var errNotSignedIn = errors.New("not signed in: use platypus-cli login, or set PLATYPUS_SERVER and PLATYPUS_TOKEN")

// connection says which server to talk to and as whom: the flags and the
// environment, and what they leave out from the profile.
type connection struct {
	Profile given  `env:"PLATYPUS_PROFILE" complete:"profile" group:"Connection" help:"The sign-in to use, by name; without it the one in use."`
	Server  given  `env:"PLATYPUS_SERVER" group:"Connection" help:"Server URL, e.g. https://platypus.example.com, in place of a sign-in."`
	Token   given  `env:"PLATYPUS_TOKEN" group:"Connection" help:"Personal access token (pat_...) for --server; prefer the environment variable to the flag, which other users can see in the process list."`
	Project given  `env:"PLATYPUS_PROJECT" group:"Connection" help:"Project, by name or ID."`
	CA      string `name:"ca" env:"PLATYPUS_CA" placeholder:"FILE" group:"Connection" help:"PEM file of a CA to trust for the server's certificate, in addition to the system roots."`
}

// given is a flag that cannot be empty: --project "$P" without P would work
// in another project than meant. An empty environment variable is none.
type given string

func (g given) Validate() error {
	if g == "" {
		return usagef("the value is empty")
	}
	return nil
}

// account is what a connection comes to.
type account struct {
	server, token, project string
	transport              *http.Transport
	// profile is the name of the sign-in that the token is from, or "".
	profile string
}

// account reads the profile where it is needed. The token of a profile goes to
// the server of that profile only.
func (c *connection) account() (*account, error) {
	if c.Token != "" && c.Server == "" {
		return nil, usagef("there is a token (PLATYPUS_TOKEN), but no server for it: set PLATYPUS_SERVER too")
	}
	if c.Token != "" && c.Profile != "" && string(c.Profile) != os.Getenv("PLATYPUS_PROFILE") {
		return nil, usagef("--profile %s would not be used, as there is a token (PLATYPUS_TOKEN or --token): leave out one of them", c.Profile)
	}
	a := &account{server: string(c.Server), token: string(c.Token), project: string(c.Project)}
	var ca []byte
	if c.Token == "" {
		store, err := profile.Open()
		if err != nil {
			return nil, err
		}
		if ca, err = a.fromProfile(store, string(c.Profile)); err != nil {
			return nil, err
		}
	}
	server, err := serverURL(a.server)
	if err != nil {
		return nil, err
	}
	a.server = server
	if c.CA != "" {
		if ca, err = os.ReadFile(c.CA); err != nil {
			return nil, usagef("--ca: %w", err)
		}
	}
	a.transport, err = newTransport(ca)
	return a, err
}

// fromProfile fills in what is missing, and returns the profile's certificate
// authority. With a server and no profile for it, there is no token: some
// commands need none.
func (a *account) fromProfile(store *profile.Store, name string) (ca []byte, err error) {
	named := name != ""
	if name = cmp.Or(name, store.Current()); name == "" {
		if a.server == "" {
			return nil, errNotSignedIn
		}
		return nil, nil
	}
	p, err := store.Get(name)
	if err != nil {
		return nil, err
	}
	if a.server != "" && !sameServer(a.server, p.Server) {
		if named {
			return nil, usagef("the profile %q is for %s, not for %s (PLATYPUS_SERVER or --server): leave out one of them", name, p.Server, a.server)
		}
		return nil, nil
	}
	a.server, a.project, a.profile = p.Server, cmp.Or(a.project, p.Project), name
	if a.token, err = store.Token(name); err != nil {
		return nil, err
	}
	if p.CA != "" {
		ca = []byte(p.CA)
	}
	return ca, nil
}

func sameServer(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(b, "/"))
}

// client is for a command that needs to be signed in.
func (c *connection) client(opts ...func(*account) api.Option) (*platypus.Client, error) {
	a, err := c.account()
	if err != nil {
		return nil, err
	}
	if a.token == "" {
		return nil, fmt.Errorf("%s: %w", a.server, errNotSignedIn)
	}
	var more []api.Option
	for _, o := range opts {
		more = append(more, o(a))
	}
	return a.client(more...)
}

// inProject is client for a command that works in a project.
func (c *connection) inProject(ctx context.Context, opts ...func(*account) api.Option) (*platypus.Client, string, error) {
	client, err := c.client(opts...)
	if err != nil {
		return nil, "", err
	}
	project, err := client.ProjectID(ctx)
	return client, project, err
}

// hostID is the ID of the host called name, or empty without a name.
func hostID(ctx context.Context, client *platypus.Client, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	h, err := client.Host(ctx, name)
	if err != nil {
		return "", err
	}
	return h.ID, nil
}

func (a *account) client(opts ...api.Option) (*platypus.Client, error) {
	return platypus.New(platypus.WithServer(a.server, a.token), platypus.WithProject(a.project),
		platypus.WithAPI(api.WithTransport(a.transport), api.WithUserAgent(userAgent)), platypus.WithAPI(opts...))
}

// newTransport trusts the system roots, and the certificates in ca (PEM).
func newTransport(ca []byte) (*http.Transport, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 330 * time.Second // a command may take 5 minutes
	if ca != nil {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(ca) {
			return nil, usagef("the certificate authority (--ca) has no PEM certificate in it")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return tr, nil
}

// protected reports whether what is sent to u cannot be read on the way:
// it is encrypted, or does not leave this machine.
func protected(u *url.URL) bool {
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	return u.Scheme == "https" || u.Scheme == "http" && local
}

// serverURL checks the address of a server and returns it without a slash at
// the end.
func serverURL(server string) (string, error) {
	u, err := url.Parse(strings.TrimRight(server, "/"))
	if err != nil || u.Host == "" || u.User != nil || !protected(u) {
		return "", usagef("server %q: want an https:// URL such as https://platypus.example.com; http:// is not encrypted and only works for this machine itself (localhost)", server)
	}
	return u.String(), nil
}
