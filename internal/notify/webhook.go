package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// AllowFlag is the server flag that lets alert channels of projects, and
// downloads of what the plugin index lists, reach internal addresses.
const AllowFlag = "--allow-internal-address"

const (
	webhookTimeout = 10 * time.Second
	maxWebhookURL  = 2048
)

// refused are the IPv4 ranges that are not on the public internet, and
// the address at which Azure serves its virtual machines. Cloud metadata
// (169.254.169.254, 100.100.100.200) is in the link-local and the CGNAT
// range.
var refused = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4", "168.63.129.16/32",
)

var (
	// Public IPv6 is 2000::/3 without what is reserved in it: protocol
	// assignments with Teredo, documentation, and 6to4, which hides an
	// IPv4 address.
	publicV6  = netip.MustParsePrefix("2000::/3")
	refusedV6 = prefixes("2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20")
	// nat64 addresses stand for the IPv4 address in their last 4 bytes.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func contains(ranges []netip.Prefix, ip netip.Addr) bool {
	for _, p := range ranges {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// ParseAllowed reads the values of AllowFlag: IP addresses, ranges and
// host names.
func ParseAllowed(list []string) (Allowed, error) {
	var out Allowed
	var errs []error
	for _, s := range list {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			ip, ipErr := netip.ParseAddr(s)
			if name := cleanHost(s); ipErr != nil && hostName.MatchString(name) {
				out.Names = append(out.Names, name)
				continue
			}
			if ipErr != nil {
				errs = append(errs, fmt.Errorf("%q is not an IP address, CIDR range or full host name without wildcards; examples: 10.0.5.0/24, chat.example.com", s))
				continue
			}
			p = netip.PrefixFrom(ip, ip.BitLen())
		}
		if p.Bits() == 0 {
			errs = append(errs, fmt.Errorf("%q allows every address; name the receivers' range instead", s))
			continue
		}
		out.Ranges = append(out.Ranges, p.Masked())
	}
	return out, errors.Join(errs...)
}

// WebhookClient posts to addresses that users chose. It leaves from the
// server's network, so it connects to public addresses only, and to the
// ones the operator allowed. The address is checked when the connection
// is made: a name may point elsewhere by then. It ignores HTTPS_PROXY,
// behind which it would not see the address; see Through.
type WebhookClient struct {
	allowed Allowed
	proxy   *url.URL
	fixed   []string
	// trusting: see Trusting.
	trusting bool
	// roots replaces the system's certificate authorities in tests.
	roots *x509.CertPool
}

// NewWebhookClient builds a client that may also reach allowed.
func NewWebhookClient(allowed Allowed) *WebhookClient {
	return &WebhookClient{allowed: allowed}
}

// permits reports whether to connect to ip. Only what the operator
// allowed passes when allowedOnly is set.
func (w *WebhookClient) permits(ip netip.Addr, allowedOnly bool) bool {
	ip = ip.Unmap().WithZone("")
	switch {
	case contains(w.allowed.Ranges, ip):
		return true
	case allowedOnly:
		return false
	case ip.Is4():
		return !contains(refused, ip)
	case nat64.Contains(ip):
		b := ip.As16()
		return w.permits(netip.AddrFrom4([4]byte(b[12:])), allowedOnly)
	}
	return publicV6.Contains(ip) && !contains(refusedV6, ip)
}

// SendError is why an address was not accepted or a message not
// delivered. It never contains the URL, which often is the credential,
// nor what the receiver answered.
type SendError struct {
	Reason string
	// Status is the HTTP status, 0 without an answer.
	Status int
	// Retry: it may work later.
	Retry bool
	// Wait is how long the receiver asks to be left alone, at least.
	Wait time.Duration
	// Answer is the start of what the receiver said with Status, for who
	// knows its format. It is not to be shown.
	Answer []byte
}

// CapWait limits a wait that a receiver asks for to a day.
func CapWait(d time.Duration) time.Duration { return min(max(d, 0), 24*time.Hour) }

func (e *SendError) Error() string { return e.Reason }

// refusedAddress names the option that allows host. For a name it does not
// tell the address: who chose the URL may not know the internal ones.
func refusedAddress(plain bool, host string) *SendError {
	allow := AllowFlag + " <address of " + host + ">"
	if ip, err := netip.ParseAddr(host); err == nil {
		allow = AllowFlag + " " + ip.Unmap().WithZone("").String()
	}
	if plain {
		return &SendError{Reason: "http:// is only for addresses that the server's operator allowed (" + allow + "); use https://"}
	}
	return &SendError{Reason: "the address is internal or reserved. The server's operator can allow it with " + allow}
}

// CheckURL returns the URL's host as it may be shown, or a SendError.
// A name that cannot be resolved now passes: it is checked again with
// every connection.
func (w *WebhookClient) CheckURL(ctx context.Context, raw string) (host string, err error) {
	if len(raw) > maxWebhookURL {
		return "", &SendError{Reason: fmt.Sprintf("the URL is longer than %d characters", maxWebhookURL)}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", &SendError{Reason: "the URL must start with https:// and name a host"}
	}
	if u.User != nil {
		return "", &SendError{Reason: "the URL must not contain a user name or password"}
	}
	if u.Fragment != "" {
		return "", &SendError{Reason: "the URL must not contain a # part"}
	}
	plain := u.Scheme == "http"
	if plain && len(w.allowed.Ranges) == 0 {
		return "", refusedAddress(plain, u.Hostname())
	}
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout/2)
	defer cancel()
	if w.proxy != nil {
		if _, err := w.route(ctx, u); err != nil {
			return "", err
		}
		return u.Host, nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return u.Host, nil
	}
	for _, ip := range ips {
		if w.permits(ip, plain) {
			return u.Host, nil
		}
	}
	return "", refusedAddress(plain, u.Hostname())
}

// Post sends body as JSON and returns the start of the answer of a
// receiver that accepted it. Any error is a SendError.
func (w *WebhookClient) Post(ctx context.Context, rawURL string, header http.Header, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, webhookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, &SendError{Reason: "the URL is not valid"}
	}
	if header != nil {
		req.Header = header.Clone()
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "Platypus-Webhook")
	way, err := w.route(ctx, req.URL)
	if err != nil {
		return nil, err
	}
	resp, err := w.client(way).Do(req)
	if err != nil {
		return nil, connectError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err := statusError(resp.StatusCode); err != nil {
		if s, bad := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 32); bad == nil {
			err.Wait = CapWait(time.Duration(s) * time.Second)
		}
		err.Answer = answer
		return nil, err
	}
	return answer, nil
}

// client is for one request: messages are too rare to keep connections.
func (w *WebhookClient) client(way route) *http.Client {
	dialer := &net.Dialer{Timeout: webhookTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || (!way.anywhere && !w.permits(ap.Addr(), way.allowedOnly)) {
			return way.refusal
		}
		return nil
	}}
	transport := &http.Transport{
		DialContext: dialer.DialContext, DisableKeepAlives: true, ForceAttemptHTTP2: true,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: w.roots},
	}
	if way.proxy != nil {
		transport.Proxy, transport.DialContext, transport.OnProxyConnectResponse = http.ProxyURL(way.proxy), dialProxy, proxyAnswered
	}
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func statusError(status int) *SendError {
	if status >= 200 && status <= 299 {
		return nil
	}
	e := &SendError{Reason: fmt.Sprintf("the receiver answered HTTP %d", status), Status: status}
	switch {
	case status >= 300 && status <= 399:
		e.Reason += ", a redirect, which is not followed"
	case status == http.StatusRequestTimeout, status == http.StatusTooManyRequests, status >= 500:
		e.Retry = true
	}
	return e
}

// connectError names the kind of failure only: the error itself has the
// URL in it.
func connectError(err error) error {
	var own *SendError
	if errors.As(err, &own) {
		return own
	}
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var netErr net.Error
	reason := "the connection failed"
	switch {
	case proxyFailed(err):
		reason = "the server's proxy could not connect to the receiver"
	case errors.As(err, &dns):
		reason = "the host name could not be resolved"
	case errors.As(err, &cert):
		reason = "the receiver's TLS certificate is not valid or not trusted"
	case errors.Is(err, syscall.ECONNREFUSED):
		reason = "the receiver refused the connection"
	case errors.As(err, &netErr) && netErr.Timeout(), errors.Is(err, context.DeadlineExceeded):
		reason = fmt.Sprintf("no answer within %d seconds", int(webhookTimeout.Seconds()))
	}
	return &SendError{Reason: reason, Retry: true}
}
