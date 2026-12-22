package notify

import (
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// fakeProxy speaks HTTP CONNECT and SOCKS5. It connects to the receiver
// whatever name it is asked for, as a proxy that resolves it so would.
type fakeProxy struct {
	addr     string
	receiver string
	refuse   bool

	mu    sync.Mutex
	asked []string
}

func (p *fakeProxy) took() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.asked
	p.asked = nil
	return out
}

func newProxy(t *testing.T, receiver string, serve func(*fakeProxy, net.Conn) (net.Conn, error)) *fakeProxy {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	p := &fakeProxy{addr: l.Addr().String(), receiver: receiver}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				up, err := serve(p, c)
				if err != nil {
					return
				}
				defer func() { _ = up.Close() }()
				go func() { _, _ = io.Copy(up, c) }()
				_, _ = io.Copy(c, up)
			}()
		}
	}()
	return p
}

func (p *fakeProxy) connect(target string) (net.Conn, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, target)
	if p.refuse {
		return nil, errors.New("refused")
	}
	return net.Dial("tcp", p.receiver)
}

func serveConnect(p *fakeProxy, c net.Conn) (net.Conn, error) {
	// Byte by byte, so nothing of the TLS after the head is read.
	var head strings.Builder
	for b := make([]byte, 1); !strings.HasSuffix(head.String(), "\r\n\r\n"); {
		if _, err := c.Read(b); err != nil {
			return nil, err
		}
		head.Write(b)
	}
	up, err := p.connect(strings.Fields(head.String())[1])
	if err != nil {
		_, _ = io.WriteString(c, "HTTP/1.1 403 no secret here\r\nContent-Length: 0\r\n\r\n")
		return nil, err
	}
	_, err = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
	return up, err
}

func serveSocks(p *fakeProxy, c net.Conn) (net.Conn, error) {
	b := make([]byte, 256)
	if _, err := io.ReadFull(c, b[:2]); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(c, b[:b[1]]); err != nil {
		return nil, err
	}
	_, _ = c.Write([]byte{5, 0})
	if _, err := io.ReadFull(c, b[:5]); err != nil {
		return nil, err
	}
	if b[3] != 3 { // not a name
		return nil, errors.New("the client resolved the name")
	}
	n := int(b[4])
	if _, err := io.ReadFull(c, b[:n+2]); err != nil {
		return nil, err
	}
	up, err := p.connect(net.JoinHostPort(string(b[:n]), url.QueryEscape(portOf(b[n:n+2]))))
	status := byte(0)
	if err != nil {
		status = 5
	}
	_, _ = c.Write([]byte{5, status, 0, 1, 0, 0, 0, 0, 0, 0})
	return up, err
}

func portOf(b []byte) string {
	if p := binary.BigEndian.Uint16(b); p != 443 {
		return "other"
	}
	return "443"
}

func TestWebhookThroughProxy(t *testing.T) {
	ServiceHosts["test"] = []string{"example.com", "fake.example"}
	defer delete(ServiceHosts, "test")
	posts := 0
	// Its certificate is for example.com and 127.0.0.1.
	receiver := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { posts++ }))
	defer receiver.Close()
	roots := x509.NewCertPool()
	roots.AddCert(receiver.Certificate())
	host := receiver.Listener.Addr().String()

	for scheme, serve := range map[string]func(*fakeProxy, net.Conn) (net.Conn, error){"http": serveConnect, "socks5": serveSocks} {
		t.Run(scheme, func(t *testing.T) {
			p := newProxy(t, host, serve)
			proxies, err := ParseProxies(scheme + "://user:secret@" + p.addr)
			if err != nil {
				t.Fatal(err)
			}
			if scheme == "socks5" { // the fake takes no password
				proxies[""].User = nil
			}
			client := func(allow ...string) *WebhookClient {
				allowed, err := ParseAllowed(allow)
				if err != nil {
					t.Fatal(err)
				}
				w := NewWebhookClient(allowed)
				w.roots = roots
				return w.Through(proxies.For("test"), "test")
			}
			for _, c := range []struct {
				name, url string
				allow     []string
				asked     string // "" when the proxy is not asked
				reason    string // "" when the message arrives
			}{
				{"a fixed host", "https://example.com/secret", nil, "example.com:443", ""},
				{"in other letters", "https://Example.COM.:443/secret", nil, "Example.COM.:443", ""},
				{"on another port", "https://example.com:8443/secret", nil, "", AllowFlag},
				{"without TLS", "http://example.com/secret", nil, "", AllowFlag},
				{"that leads elsewhere", "https://fake.example/secret", nil, "fake.example:443", "certificate"},
				{"an unknown host", "https://www.example.com/secret", nil, "", AllowFlag},
				{"a name the operator allowed", "https://www.example.com/secret", []string{"www.example.com"}, "www.example.com:443", ""},
				{"a name below it", "https://a.www.example.com/secret", []string{"www.example.com"}, "", AllowFlag},
				{"an internal address", "https://" + host + "/secret", nil, "", AllowFlag},
				{"an internal name", "https://localhost/secret", nil, "", AllowFlag},
				{"an allowed address", "https://" + host + "/secret", []string{"127.0.0.0/8"}, "", ""},
				{"a public address beside it", "https://8.8.8.8/secret", []string{"127.0.0.0/8"}, "", AllowFlag},
			} {
				w := client(c.allow...)
				posts = 0
				_, err := w.Post(t.Context(), c.url, nil, nil)
				if asked := strings.Join(p.took(), " "); asked != c.asked {
					t.Errorf("%s: the proxy was asked for %q, want %q", c.name, asked, c.asked)
				}
				if (err == nil) != (c.reason == "") || (err == nil) != (posts == 1) || (err != nil && !strings.Contains(err.Error(), c.reason)) {
					t.Errorf("%s: %v after %d posts, want %q", c.name, err, posts, c.reason)
				}
				if err != nil && (strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), p.addr)) {
					t.Errorf("%s: the error says too much: %v", c.name, err)
				}
				if _, checked := w.CheckURL(t.Context(), c.url); (checked == nil) != (c.reason != AllowFlag) {
					t.Errorf("%s: CheckURL: %v", c.name, checked)
				}
			}

			// A proxy that fails is no reason to go directly, even where that
			// would work.
			posts = 0
			p.refuse = true
			var failed *SendError
			if _, err := client("127.0.0.0/8").Post(t.Context(), "https://example.com/secret", nil, nil); !errors.As(err, &failed) || !failed.Retry ||
				!strings.Contains(failed.Reason, "the server's proxy") || strings.Contains(failed.Reason, "secret") {
				t.Errorf("refused by the proxy: %v", err)
			}
			proxies[""].Host = "127.0.0.1:1"
			if _, err := client().Post(t.Context(), "https://example.com/secret", nil, nil); !errors.As(err, &failed) || !failed.Retry ||
				failed.Reason != "the server's proxy cannot be reached" {
				t.Errorf("no proxy: %v", err)
			}
			if posts > 0 {
				t.Error("sent without the proxy")
			}
		})
	}
}

func TestParseProxies(t *testing.T) {
	p, err := ParseProxies(" slack=http://u:a%2C=b@px:3128, socks5://10.0.0.5:1080 ,")
	if err != nil {
		t.Fatal(err)
	}
	if pw, _ := p.For("slack").User.Password(); pw != "a,=b" || p.For("feishu").Host != "10.0.0.5:1080" || p.String() != "all,slack" {
		t.Fatalf("%v: slack %v, feishu %v", p, p.For("slack"), p.For("feishu"))
	}
	if p, err := ParseProxies(""); err != nil || len(p) > 0 || p.For("slack") != nil {
		t.Fatalf("no proxy: %v, %v", p, err)
	}
	for _, bad := range []string{"px:3128", "ftp://px", "http://", "http://u:secret%zz@px", "mail=http://px", "http://px,http://py", "slack=http://px,slack=http://py"} {
		if _, err := ParseProxies(bad); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("ParseProxies(%q): %v", bad, err)
		}
	}
}
