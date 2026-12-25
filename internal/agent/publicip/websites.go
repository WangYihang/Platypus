package publicip

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// websites tell who asks them its address. Each has a name with only A and one
// with only AAAA records. The second provider is for when the first is down or
// blocked.
var websites = [2][]string{
	{"api.ipify.org", "v4.ident.me"},
	{"api6.ipify.org", "v6.ident.me"},
}

// askWebsites asks one after the other.
func (f *Finder) askWebsites(ctx context.Context, v6 bool) (a netip.Addr, by string) {
	ctx, cancel := context.WithTimeout(ctx, websiteWait)
	defer cancel()
	family, network := 0, "tcp4"
	if v6 {
		family, network = 1, "tcp6"
	}
	for _, host := range websites[family] {
		if a := f.website(ctx, "https://"+host, network); a.IsValid() {
			return a, host
		}
	}
	return netip.Addr{}, ""
}

// askWebsite returns the address that url answers with, the zero one on any
// failure. It connects over network only, so that the answer is of the family.
func askWebsite(ctx context.Context, url, network string) netip.Addr {
	const wait = 800 * time.Millisecond
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			return (&net.Dialer{Timeout: wait}).DialContext(ctx, network, address)
		},
		TLSHandshakeTimeout:   wait,
		ResponseHeaderTimeout: wait,
		DisableKeepAlives:     true,
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return netip.Addr{}
	}
	req.Header.Set("User-Agent", "platypus-agent/public-ip-probe")
	resp, err := client.Do(req)
	if err != nil {
		return netip.Addr{}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return netip.Addr{}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return netip.Addr{}
	}
	a, _ := netip.ParseAddr(strings.TrimSpace(string(body)))
	return a
}
