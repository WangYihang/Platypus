// Package api has every operation of the REST API of a Platypus server of
// version 2 as a method of Client. Most programs need only the package
// platypus above it, whose API method gives a Client.
//
// The operations keep their names as the API does. The names of the types come
// from the server's code and may change in a minor version.
//
// In an answer, a field that the server did not send is empty. In a request,
// a field that may be left out is a pointer, and nil leaves it out: new(false)
// is not the same as nil.
package api

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client talks to one server with one token. It is safe for use by several
// goroutines.
type Client struct {
	address   string
	token     string
	userAgent string
	retries   int
	http      *http.Client
	wait      waiter
}

// Option changes a Client in New.
type Option func(*options)

type options struct {
	client    Client
	transport http.RoundTripper
	ca        []byte
}

// WithCA trusts only this certificate authority (PEM), for a server whose
// certificate is not from a public one. It has no effect with WithTransport.
func WithCA(pem []byte) Option {
	return func(o *options) { o.ca = append([]byte{}, pem...) } // nil is an error too, not the public authorities
}

// WithRetries sets how often a call that is safe to repeat is repeated; 3
// without it.
func WithRetries(n int) Option { return func(o *options) { o.client.retries = n } }

// WithUserAgent names the program; the server keeps it in the activity log.
func WithUserAgent(name string) Option { return func(o *options) { o.client.userAgent = name } }

// WithTransport replaces how requests are sent, for example to use a proxy.
func WithTransport(t http.RoundTripper) Option { return func(o *options) { o.transport = t } }

// New is a client for the server at address, such as
// https://platypus.example.com. token is a personal access token (pat_...); it
// may be empty for the few operations that need none.
func New(address, token string, opts ...Option) (*Client, error) {
	address = strings.TrimRight(address, "/")
	if err := checkAddress(address); err != nil {
		return nil, err
	}
	o := options{client: Client{address: address, token: token, userAgent: "platypus-go", retries: 3, wait: sleep}}
	for _, opt := range opts {
		opt(&o)
	}
	if o.transport == nil {
		t, err := newTransport(o.ca)
		if err != nil {
			return nil, err
		}
		o.transport = t
	}
	c := o.client
	c.http = &http.Client{
		Transport: o.transport,
		// The API does not redirect, and the token must not follow one.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &c, nil
}

// checkAddress refuses to send the token where it could be read on the way.
func checkAddress(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("the address must look like https://platypus.example.com")
	}
	if u.Scheme == "https" || u.Scheme == "http" && isThisComputer(u.Hostname()) {
		return nil
	}
	return errors.New("the address must start with https://: the token would be readable on the way")
}

func isThisComputer(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func newTransport(ca []byte) (*http.Transport, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 330 * time.Second // a command may take 5 minutes
	if ca == nil {
		return t, nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("no certificate in the certificate authority (PEM)")
	}
	t.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	return t, nil
}
