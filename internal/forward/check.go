package forward

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What a check of a connection (#606) finds, beside the codes of a refusal.
const (
	CheckOpen         = "open"
	CheckNameNotFound = "name_not_found"
	CheckNameFailed   = "name_lookup_failed"

	CheckNotTLS    = "not_tls"
	CheckTLSClosed = "closed"
	CheckTLSFailed = "failed"

	CertExpired     = "expired"
	CertNotYetValid = "not_yet_valid"
	CertWrongName   = "wrong_name"
	CertUntrusted   = "untrusted"
)

const (
	// checkStep is the time for each of name, connection and TLS.
	checkStep = 5 * time.Second
	// MaxCheckTime is the time of a whole check.
	MaxCheckTime = 3 * checkStep
	// MaxCheckAddresses is how many addresses of a name are tried.
	MaxCheckAddresses = 8
)

// Check answers whether the host reaches one address and port. No list of
// targets applies: it returns nothing of what a service says but its
// certificate, and who may ask may also run commands.
func (c *Connector) Check(ctx context.Context, req *v2pb.ConnectCheckRequest) *v2pb.ConnectCheckResponse {
	host, err := NormalHost(req.GetHost())
	if err != nil || req.GetPort() == 0 || req.GetPort() > 65535 {
		return &v2pb.ConnectCheckResponse{Error: "the target is not a host and a port"}
	}
	resp := &v2pb.ConnectCheckResponse{}
	start := time.Now()
	ips := c.lookupForCheck(ctx, host, resp)
	resp.LookupMs = since(start)
	if n := len(ips) - MaxCheckAddresses; n > 0 {
		ips, resp.MoreAddresses = ips[:MaxCheckAddresses], uint32(n)
	}
	conn := tryAll(ctx, ips, uint16(req.GetPort()), resp)
	if conn == nil {
		return resp
	}
	defer func() { _ = conn.Close() }()
	if req.GetTls() {
		resp.Tls = checkTLS(ctx, conn, host)
	}
	return resp
}

func since(t time.Time) uint32 { return uint32(time.Since(t).Milliseconds()) }

// lookupForCheck returns the addresses of host, each once, or notes in resp
// why there are none.
func (c *Connector) lookupForCheck(ctx context.Context, host string, resp *v2pb.ConnectCheckResponse) []netip.Addr {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}
	}
	ctx, cancel := context.WithTimeout(ctx, checkStep)
	defer cancel()
	ips, err := c.lookupName(ctx, host)
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns) && dns.IsNotFound, err == nil && len(ips) == 0:
		resp.LookupError = CheckNameNotFound
	case err != nil:
		resp.LookupError, resp.LookupDetail = CheckNameFailed, err.Error()
	}
	var out []netip.Addr
	for _, ip := range ips {
		if ip = ip.Unmap(); !slices.Contains(out, ip) {
			out = append(out, ip)
		}
	}
	return out
}

// tryAll connects to all addresses at once, notes each in resp, and returns
// the connection to the first open one.
func tryAll(ctx context.Context, ips []netip.Addr, port uint16, resp *v2pb.ConnectCheckResponse) *net.TCPConn {
	ctx, cancel := context.WithTimeout(ctx, checkStep)
	defer cancel()
	conns := make([]*net.TCPConn, len(ips))
	resp.Addresses = make([]*v2pb.ConnectCheckAddress, len(ips))
	var wg sync.WaitGroup
	for i, ip := range ips {
		wg.Go(func() {
			start := time.Now()
			conn, err := dialAddr(ctx, netip.AddrPortFrom(ip, port), 1)
			a := &v2pb.ConnectCheckAddress{Address: ip.String(), Result: CheckOpen, Ms: since(start)}
			if err != nil {
				a.Result, a.Detail = whyNot(err)
			}
			conns[i], resp.Addresses[i] = conn, a
		})
	}
	wg.Wait()
	var first *net.TCPConn
	for _, conn := range conns {
		switch {
		case conn == nil:
		case first == nil:
			first = conn
		default:
			_ = conn.Close()
		}
	}
	return first
}

// whyNot is the code for a failed connection and, where that says too little,
// the words of the operating system.
func whyNot(err error) (code, detail string) {
	var refusal *Refusal
	_ = errors.As(dialRefusal(err), &refusal)
	var errno syscall.Errno
	if refusal.Code == CodeUnreachable && errors.As(err, &errno) {
		detail = errno.Error()
	}
	return refusal.Code, detail
}

// checkTLS does a handshake over conn and judges the certificate by the
// clock and the certificate authorities of this machine.
func checkTLS(ctx context.Context, conn *net.TCPConn, host string) *v2pb.ConnectCheckTLS {
	ctx, cancel := context.WithTimeout(ctx, checkStep)
	defer cancel()
	out := &v2pb.ConnectCheckTLS{Address: conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap().String()}
	conf := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // G402: nothing is sent; judge says what is wrong instead of ending the handshake
		MinVersion:         tls.VersionTLS10,
		// Called also when the server then asks for a certificate of ours.
		VerifyConnection: func(s tls.ConnectionState) error {
			out.Certificate = judge(s.PeerCertificates, host, time.Now(), nil)
			return nil
		},
	}
	if _, err := netip.ParseAddr(host); err != nil {
		conf.ServerName = host
	}
	start := time.Now()
	client := tls.Client(conn, conf)
	err := client.HandshakeContext(ctx)
	out.Ms = since(start)
	var notTLS tls.RecordHeaderError
	switch {
	case err == nil:
		out.Version = tls.VersionName(client.ConnectionState().Version)
	case errors.As(err, &notTLS):
		out.Error = CheckNotTLS
	case errors.Is(err, io.EOF), errors.Is(err, syscall.ECONNRESET):
		out.Error = CheckTLSClosed
	case ctx.Err() != nil:
		out.Error = CodeTimeout
	default:
		out.Error, out.Detail = CheckTLSFailed, err.Error()
	}
	return out
}

// judge describes the certificate of a server and names all that is wrong
// with it. A nil roots are those of the system.
func judge(chain []*x509.Certificate, host string, now time.Time, roots *x509.CertPool) *v2pb.ConnectCheckCertificate {
	if len(chain) == 0 {
		return nil
	}
	cert := chain[0]
	out := &v2pb.ConnectCheckCertificate{
		Subject: cmp.Or(cert.Subject.CommonName, cert.Subject.String()),
		Issuer:  cmp.Or(cert.Issuer.CommonName, cert.Issuer.String()),
		Names:   cert.DNSNames, NotBeforeUnix: cert.NotBefore.Unix(), NotAfterUnix: cert.NotAfter.Unix(),
	}
	for _, ip := range cert.IPAddresses {
		out.Names = append(out.Names, ip.String())
	}
	at := now
	switch {
	case now.After(cert.NotAfter):
		out.Problems, at = append(out.Problems, CertExpired), cert.NotAfter
	case now.Before(cert.NotBefore):
		out.Problems, at = append(out.Problems, CertNotYetValid), cert.NotBefore
	}
	if cert.VerifyHostname(host) != nil {
		out.Problems = append(out.Problems, CertWrongName)
	}
	between := x509.NewCertPool()
	for _, c := range chain[1:] {
		between.AddCert(c)
	}
	// Whether it is trusted, apart from its dates.
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, Intermediates: between, CurrentTime: at}); err != nil {
		out.Problems = append(out.Problems, CertUntrusted)
	}
	return out
}
