package forward

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// leadsTo is a Connector whose DNS has one name.
func leadsTo(err error, ips ...string) *Connector {
	return &Connector{lookup: func(context.Context, string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, ip := range ips {
			out = append(out, netip.MustParseAddr(ip))
		}
		return out, err
	}}
}

func check(t *testing.T, c *Connector, host string, addr net.Addr, tls bool) *v2pb.ConnectCheckResponse {
	t.Helper()
	resp := c.Check(context.Background(), &v2pb.ConnectCheckRequest{Host: host, Port: uint32(addr.(*net.TCPAddr).Port), Tls: tls})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	return resp
}

func TestCheckSaysWhatHappened(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// The second form of the same address is no second address.
	c := leadsTo(nil, "127.0.0.1", "::ffff:127.0.0.1")
	got := check(t, c, "db.internal", ln.Addr(), false).Addresses
	if len(got) != 1 || got[0].Address != "127.0.0.1" || got[0].Result != CheckOpen {
		t.Errorf("open port: %v", got)
	}
	_ = ln.Close()
	if got = check(t, c, "db.internal", ln.Addr(), false).Addresses; got[0].Result != CodeConnectionRefused {
		t.Errorf("closed port: %v", got)
	}

	var many []string
	for i := range MaxCheckAddresses + 3 {
		many = append(many, fmt.Sprintf("127.0.0.%d", i+1))
	}
	if resp := check(t, leadsTo(nil, many...), "many.internal", ln.Addr(), false); len(resp.Addresses) != MaxCheckAddresses || resp.MoreAddresses != 3 {
		t.Errorf("%d tried, %d left out", len(resp.Addresses), resp.MoreAddresses)
	}

	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{IsNotFound: true}, CheckNameNotFound},
		{&net.DNSError{Err: "server misbehaving"}, CheckNameFailed},
		{context.DeadlineExceeded, CheckNameFailed},
	} {
		if resp := check(t, leadsTo(tc.err), "db.internal", ln.Addr(), false); resp.LookupError != tc.want || len(resp.Addresses) != 0 {
			t.Errorf("lookup says %v: %v", tc.err, resp)
		}
	}
}

func TestCheckTakesOneTarget(t *testing.T) {
	for _, host := range []string{"", "10.0.0.0/24", "a,b", "*.internal", "fe80::1%eth0", "http://a"} {
		if NewConnector().Check(t.Context(), &v2pb.ConnectCheckRequest{Host: host, Port: 80}).Error == "" {
			t.Errorf("%q was taken", host)
		}
	}
	for _, port := range []uint32{0, 65536} {
		if NewConnector().Check(t.Context(), &v2pb.ConnectCheckRequest{Host: "127.0.0.1", Port: port}).Error == "" {
			t.Errorf("port %d was taken", port)
		}
	}
}

func TestWhyNot(t *testing.T) {
	op := func(err error) error { return &net.OpError{Op: "dial", Err: err} }
	for _, tc := range []struct {
		err          error
		code, detail string
	}{
		{op(syscall.ECONNREFUSED), CodeConnectionRefused, ""},
		{op(context.DeadlineExceeded), CodeTimeout, ""},
		{op(syscall.EHOSTUNREACH), CodeUnreachable, syscall.EHOSTUNREACH.Error()},
		{errors.New("other"), CodeUnreachable, ""},
	} {
		if code, detail := whyNot(tc.err); code != tc.code || detail != tc.detail {
			t.Errorf("%v: %s, %q", tc.err, code, detail)
		}
	}
}

func TestCheckTLS(t *testing.T) {
	srv := httptest.NewTLSServer(nil) // for example.com and 127.0.0.1
	defer srv.Close()
	for host, want := range map[string][]string{
		"127.0.0.1":     {CertUntrusted},
		"example.com":   {CertUntrusted},
		"other.example": {CertWrongName, CertUntrusted},
	} {
		got := check(t, leadsTo(nil, "127.0.0.1"), host, srv.Listener.Addr(), true).Tls
		if got.Error != "" || !slices.Equal(got.Certificate.Problems, want) || got.Version != "TLS 1.3" {
			t.Errorf("%s: %v, want %v", host, got, want)
		}
	}
	plain := httptest.NewServer(nil)
	defer plain.Close()
	if got := check(t, leadsTo(nil), "127.0.0.1", plain.Listener.Addr(), true).Tls; got.Error != CheckNotTLS {
		t.Errorf("a port without TLS: %v", got)
	}

	// As PostgreSQL does.
	hangsUp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hangsUp.Close()
	go func() {
		if c, err := hangsUp.Accept(); err == nil {
			_, _ = c.Read(make([]byte, 1))
			_ = c.Close()
		}
	}()
	if got := check(t, leadsTo(nil), "127.0.0.1", hangsUp.Addr(), true).Tls; got.Error != CheckTLSClosed {
		t.Errorf("a port that hangs up: %v", got)
	}

	cert := srv.Certificate()
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	for name, tc := range map[string]struct {
		now  time.Time
		want string
	}{
		"valid":   {cert.NotBefore.Add(time.Hour), ""},
		"expired": {cert.NotAfter.Add(time.Hour), CertExpired},
		"future":  {cert.NotBefore.Add(-time.Hour), CertNotYetValid},
	} {
		if got := judge([]*x509.Certificate{cert}, "example.com", tc.now, roots); strings.Join(got.Problems, ",") != tc.want {
			t.Errorf("%s: %v", name, got.Problems)
		}
	}
}
