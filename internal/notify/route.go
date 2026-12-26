package notify

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// ProxyFlag is the server flag that has alert channels sent through a
// proxy.
const ProxyFlag = "--alert-channel-proxy"

// ServiceHosts are the kinds of channels, with the hosts of the service
// that a proxy may be asked for without the operator naming them.
var ServiceHosts = map[string][]string{
	"json":     nil,
	"slack":    {"hooks.slack.com", "hooks.slack-gov.com", "discord.com"},
	"feishu":   {"open.feishu.cn", "open.larksuite.com"},
	"telegram": {"api.telegram.org"},
	"wecom":    {"qyapi.weixin.qq.com"},
	"dingtalk": {"oapi.dingtalk.com"},
	"ntfy":     {"ntfy.sh"},
	"gotify":   nil,
	"bark":     {"api.day.app"},
	"discord":  {"discord.com", "discordapp.com"},
}

// Allowed is what the operator lets channels reach besides public
// addresses.
type Allowed struct {
	Ranges []netip.Prefix
	// Names are hosts a proxy may be asked for. Without a proxy they do
	// nothing: the address of a host is checked then.
	Names []string
}

// hostName is a full name, as an address with a mistake in it is not.
var hostName = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)

func cleanHost(s string) string { return strings.ToLower(strings.TrimSuffix(s, ".")) }

// Proxies are the proxies of channels by kind, "" for all other kinds.
type Proxies map[string]*url.URL

// ParseProxies reads the value of ProxyFlag, a comma-separated list of
// "URL" and "kind=URL". Its error does not repeat a URL, which may have a
// password in it.
func ParseProxies(value string) (Proxies, error) {
	out := Proxies{}
	kinds := slices.Sorted(maps.Keys(ServiceHosts))
	for i, s := range strings.Split(value, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		kind, raw, named := strings.Cut(s, "=")
		if !named || strings.Contains(kind, ":") {
			kind, raw = "", s
		}
		if kind != "" && !slices.Contains(kinds, kind) {
			return nil, fmt.Errorf("entry %d: %q is not a kind of channel; there are %s", i+1, kind, strings.Join(kinds, ", "))
		}
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || !slices.Contains([]string{"http", "https", "socks5"}, u.Scheme) {
			return nil, fmt.Errorf("entry %d is not a proxy such as socks5://10.0.0.5:1080, http://... or https://... (in a user name or password, write , as %%2C)", i+1)
		}
		if _, twice := out[kind]; twice {
			return nil, fmt.Errorf("entry %d: there is a proxy for the same channels already", i+1)
		}
		out[kind] = u
	}
	return out, nil
}

// For returns the proxy of a kind of channel, nil for none.
func (p Proxies) For(kind string) *url.URL {
	if u, ok := p[kind]; ok {
		return u
	}
	return p[""]
}

// String names the kinds that have a proxy, for the log.
func (p Proxies) String() string {
	names := slices.Sorted(maps.Keys(p))
	if len(names) > 0 && names[0] == "" {
		names[0] = "all"
	}
	return strings.Join(names, ",")
}

// Through returns the client that sends through proxy, which it asks for
// the hosts of kind's service and the names that the operator allowed. It does not check what these resolve to, which only
// the proxy knows: the certificate has to be valid for the name. With a
// nil proxy it is the client itself.
func (w *WebhookClient) Through(proxy *url.URL, kind string) *WebhookClient {
	if proxy == nil {
		return w
	}
	c := *w
	c.proxy, c.fixed = proxy, ServiceHosts[kind]
	return &c
}

// Trusting returns the client for a URL that the operator chose: it goes
// there directly and does not check the address.
func (w *WebhookClient) Trusting() *WebhookClient {
	c := *w
	c.trusting = true
	return &c
}

// WithTLS returns the client that trusts roots, the system's if nil, and shows
// certs to a receiver that asks.
func (w *WebhookClient) WithTLS(roots *x509.CertPool, certs []tls.Certificate) *WebhookClient {
	c := *w
	c.roots, c.certs = roots, certs
	return &c
}

// route is the way to one receiver.
type route struct {
	// anywhere: connect to any address.
	anywhere bool
	proxy    *url.URL
	// allowedOnly: connect to addresses that the operator allowed, not to
	// public ones.
	allowedOnly bool
	refusal     *SendError
}

// route decides how u is reached. What it refuses never goes another way,
// nor does a message that the proxy did not pass on.
func (w *WebhookClient) route(ctx context.Context, u *url.URL) (route, error) {
	plain := u.Scheme != "https"
	if w.trusting {
		return route{anywhere: true}, nil
	}
	if w.proxy == nil {
		return route{allowedOnly: plain, refusal: refusedAddress(plain, u.Hostname())}, nil
	}
	host := cleanHost(u.Hostname())
	fixed := slices.Contains(w.fixed, host) && (u.Port() == "" || u.Port() == "443")
	if !plain && (fixed || slices.Contains(w.allowed.Names, host)) {
		return route{proxy: w.proxy}, nil
	}
	refusal := &SendError{Reason: "this server sends through a proxy, which it asks only for the hosts of known services. The server's operator can allow this one with " +
		AllowFlag + " " + host + ", or with its address if it is internal"}
	if len(w.allowed.Ranges) == 0 {
		return route{}, refusal
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 || slices.ContainsFunc(ips, func(ip netip.Addr) bool { return !w.permits(ip, true) }) {
		return route{}, refusal
	}
	return route{allowedOnly: true, refusal: refusal}, nil
}

// dialProxy connects to the proxy, whose address is the operator's choice.
func dialProxy(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := (&net.Dialer{Timeout: webhookTimeout}).DialContext(ctx, network, address)
	if err != nil {
		return nil, &SendError{Reason: "the server's proxy cannot be reached", Retry: true}
	}
	return c, nil
}

func proxyAnswered(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	return &SendError{Reason: fmt.Sprintf("the server's proxy refused the connection with HTTP %d", resp.StatusCode), Retry: true}
}

// proxyFailed reports whether a SOCKS proxy did not connect.
func proxyFailed(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && strings.HasPrefix(op.Op, "socks")
}
