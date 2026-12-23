package notify

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// NewFetchClient builds the client for URLs that a document names, and
// for the document itself: the plugin index and the builds it lists. The
// operator chose the document's address, trusted, so its host may be
// anywhere (an internal mirror). Any other host, also one a redirect
// leads to, follows the rules of WebhookClient: public addresses, and
// the allowed ones. Unlike a webhook it follows redirects, as downloads
// of releases do, takes plain http://, as builds are signed, and uses
// the server's proxy.
func NewFetchClient(trusted string, allowed Allowed, timeout time.Duration) *http.Client {
	return newFetchClient(trusted, allowed, timeout, http.ProxyFromEnvironment)
}

func newFetchClient(trusted string, allowed Allowed, timeout time.Duration, proxy func(*http.Request) (*url.URL, error)) *http.Client {
	f := &fetchTransport{rules: NewWebhookClient(allowed), proxy: proxy}
	if u, err := url.Parse(trusted); err == nil {
		f.trusted = u.Hostname()
	}
	anywhere := &net.Dialer{Timeout: 30 * time.Second}
	checked := &net.Dialer{Timeout: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !f.rules.permits(ap.Addr(), false) {
			return refusedAddress(false, ap.Addr().String())
		}
		return nil
	}}
	f.direct = http.DefaultTransport.(*http.Transport).Clone()
	f.direct.Proxy = nil
	f.direct.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if host, _, err := net.SplitHostPort(address); err == nil && f.trusts(host) {
			return anywhere.DialContext(ctx, network, address)
		}
		return checked.DialContext(ctx, network, address)
	}
	f.proxied = http.DefaultTransport.(*http.Transport).Clone()
	f.proxied.Proxy = proxy
	return &http.Client{Transport: f, Timeout: timeout}
}

// fetchTransport decides per request, redirects included, how to get it.
type fetchTransport struct {
	trusted         string
	rules           *WebhookClient
	proxy           func(*http.Request) (*url.URL, error)
	direct, proxied *http.Transport
}

func (f *fetchTransport) trusts(host string) bool {
	return f.trusted != "" && strings.EqualFold(host, f.trusted)
}

// RoundTrip implements http.RoundTripper.
func (f *fetchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	proxy, err := f.proxy(req)
	if err != nil {
		return nil, err
	}
	if proxy == nil {
		return f.direct.RoundTrip(req)
	}
	if err := f.checkProxied(req.Context(), req.URL.Hostname()); err != nil {
		return nil, err
	}
	return f.proxied.RoundTrip(req)
}

// checkProxied refuses host when this server resolves it to an address
// that is not permitted. The proxy connects, so that is as close as it
// gets; a name only the proxy can resolve passes.
func (f *fetchTransport) checkProxied(ctx context.Context, host string) error {
	if f.trusts(host) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout/2)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil
	}
	for _, ip := range ips {
		if !f.rules.permits(ip, false) {
			return refusedAddress(false, ip.String())
		}
	}
	return nil
}
