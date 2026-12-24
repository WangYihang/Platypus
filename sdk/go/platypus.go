// Package platypus works with the hosts of a Platypus server of version 2:
// run commands, copy files, read alerts.
//
//	client, err := platypus.New()
//	host, err := client.Host(ctx, "web-1")
//	result, err := host.Exec(ctx, "uname", "-r")
//
// What has no call here is a method of Client.API.
package platypus

import (
	"cmp"
	"errors"
	"fmt"
	"os"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// Client works with one project of one server. It is safe for use by several
// goroutines.
type Client struct {
	api     *api.Client
	address string
	project *project
}

// Option changes a Client in New.
type Option func(*options)

type options struct {
	server, token, project string
	ca                     []byte
	given                  bool // with WithServer
	api                    []api.Option
}

// WithServer sets the server, such as https://platypus.example.com, and a
// personal access token (pat_...) for it. New then reads nothing from the
// environment.
func WithServer(address, token string) Option {
	return func(o *options) { o.server, o.token, o.given = address, token, true }
}

// WithProject sets the project, by name or ID. A token that sees only one
// project needs none.
func WithProject(name string) Option { return func(o *options) { o.project = name } }

// WithCA trusts only this certificate authority (PEM), for a server whose
// certificate is not from a public one.
func WithCA(pem []byte) Option {
	return func(o *options) { o.ca = append([]byte{}, pem...) } // nil is an error too, not the public authorities
}

// WithAPI passes on options for the requests, such as api.WithUserAgent.
func WithAPI(opts ...api.Option) Option {
	return func(o *options) { o.api = append(o.api, opts...) }
}

// New is a client for the server in the environment, or for that of
// WithServer. The variables are PLATYPUS_SERVER, PLATYPUS_TOKEN,
// PLATYPUS_PROJECT and PLATYPUS_CA, the file of a certificate authority. It
// sends nothing yet.
func New(opts ...Option) (*Client, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if !o.given {
		if err := o.readEnvironment(); err != nil {
			return nil, err
		}
	}
	if o.ca != nil {
		o.api = append(o.api, api.WithCA(o.ca))
	}
	c, err := api.New(o.server, o.token, o.api...)
	if err != nil {
		return nil, err
	}
	return &Client{api: c, address: o.server, project: &project{name: o.project}}, nil
}

func (o *options) readEnvironment() error {
	o.server, o.token = os.Getenv("PLATYPUS_SERVER"), os.Getenv("PLATYPUS_TOKEN")
	if o.server == "" || o.token == "" {
		return errors.New("no server: set PLATYPUS_SERVER and PLATYPUS_TOKEN, or use WithServer")
	}
	o.project = cmp.Or(o.project, os.Getenv("PLATYPUS_PROJECT"))
	if file := os.Getenv("PLATYPUS_CA"); file != "" && o.ca == nil {
		pem, err := os.ReadFile(file) //nolint:gosec // G304: whoever sets the environment runs the program
		if err != nil {
			return fmt.Errorf("PLATYPUS_CA: %w", err)
		}
		o.ca = pem
	}
	return nil
}

// API has every operation of the REST API as a method. The names of its types
// may change in a minor version. ProjectID gives the project that most need.
func (c *Client) API() *api.Client { return c.api }
