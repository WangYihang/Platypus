package notify

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestWebhookAddresses(t *testing.T) {
	allowed, err := ParseAllowed([]string{"10.0.5.0/24", " fd00::7 ", ""})
	if err != nil {
		t.Fatal(err)
	}
	w := NewWebhookClient(allowed)
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700:4700::1111": true, "::ffff:8.8.8.8": true, "64:ff9b::8.8.8.8": true,
		"10.0.5.9": true, "::ffff:10.0.5.9": true, "fd00::7": true,
		"10.0.6.1": false, "127.0.0.1": false, "0.0.0.0": false, "169.254.169.254": false, "100.100.100.200": false,
		"172.31.0.1": false, "192.168.1.1": false, "168.63.129.16": false, "224.0.0.1": false, "255.255.255.255": false,
		"::1": false, "::": false, "fe80::1%eth0": false, "fd00::8": false, "ff02::1": false,
		"::ffff:127.0.0.1": false, "::127.0.0.1": false, "64:ff9b::127.0.0.1": false, "64:ff9b:1::1": false,
		"2002:7f00:1::": false, "2001:0:1::": false, "2001:db8::1": false,
	} {
		if got := w.permits(netip.MustParseAddr(ip), false); got != want {
			t.Errorf("permits(%s) = %v, want %v", ip, got, want)
		}
	}
	if w.permits(netip.MustParseAddr("8.8.8.8"), true) || !w.permits(netip.MustParseAddr("10.0.5.9"), true) {
		t.Error("plain HTTP is for the allowed addresses only")
	}
	for _, bad := range []string{"0.0.0.0/0", "::/0", "intranet", "10.0.0.0/33", "*.example.com", "10.0.5", "https://example.com"} {
		if _, err := ParseAllowed([]string{bad}); err == nil {
			t.Errorf("ParseAllowed(%q) passed", bad)
		}
	}
}

func TestWebhookCheckURL(t *testing.T) {
	open, _ := ParseAllowed([]string{"10.0.5.0/24"})
	for _, c := range []struct {
		url    string
		allow  Allowed
		host   string
		reason string
	}{
		{"https://8.8.8.8/services/T0/secret", Allowed{}, "8.8.8.8", ""},
		{"https://8.8.8.8:8443/x?token=secret", Allowed{}, "8.8.8.8:8443", ""},
		{"http://10.0.5.9:8080/secret", open, "10.0.5.9:8080", ""},
		{"https://10.0.5.9/secret", Allowed{}, "", AllowFlag + " 10.0.5.9"},
		{"https://localhost/secret", Allowed{}, "", AllowFlag + " <address of localhost>"},
		{"http://8.8.8.8/secret", Allowed{}, "", "https://"},
		{"http://8.8.8.8/secret", open, "", AllowFlag},
		{"https://user:secret@8.8.8.8/", Allowed{}, "", "user name"},
		{"https://8.8.8.8/#secret", Allowed{}, "", "#"},
		{"ftp://8.8.8.8/secret", Allowed{}, "", "https://"},
		{"https:///secret", Allowed{}, "", "host"},
		{"https://8.8.8.8/%zzsecret", Allowed{}, "", "https://"},
		{"https://8.8.8.8/" + strings.Repeat("a", maxWebhookURL), Allowed{}, "", "longer"},
	} {
		host, err := NewWebhookClient(c.allow).CheckURL(t.Context(), c.url)
		if host != c.host || (err == nil) != (c.reason == "") || (err != nil && !strings.Contains(err.Error(), c.reason)) {
			t.Errorf("CheckURL(%.60q) = %q, %v; want %q, %q", c.url, host, err, c.host, c.reason)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("the error quotes the URL: %v", err)
		}
	}
}

func TestWebhookPost(t *testing.T) {
	status := http.StatusOK
	var got []byte
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		got, _ = io.ReadAll(r.Body)
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte("private answer"))
	}))
	defer srv.Close()
	loopback, _ := ParseAllowed([]string{"127.0.0.0/8"})
	trusting := NewWebhookClient(loopback)
	trusting.roots = x509.NewCertPool()
	trusting.roots.AddCert(srv.Certificate())
	post := func(w *WebhookClient, url string) *SendError {
		_, err := w.Post(t.Context(), url+"/secret", nil, []byte(`{}`))
		if err == nil {
			return nil
		}
		var failed *SendError
		if !errors.As(err, &failed) {
			t.Fatalf("not a SendError: %v", err)
		}
		told := err.Error()
		if strings.Contains(url, "127.0.0.1") { // who wrote an address may read which one to allow
			told = strings.Replace(told, AllowFlag+" 127.0.0.1", "", 1)
		}
		for _, private := range []string{"secret", "127.0.0.1", "private"} {
			if strings.Contains(told, private) {
				t.Errorf("the error tells %q: %v", private, err)
			}
		}
		return failed
	}
	if err := post(trusting, srv.URL); err != nil || string(got) != `{}` {
		t.Fatalf("post: %v, body %s", err, got)
	}
	for code, retry := range map[int]bool{302: false, 400: false, 404: false, 408: true, 410: false, 429: true, 500: true, 503: true} {
		status = code
		before := calls
		if err := post(trusting, srv.URL); err == nil || err.Status != code || err.Retry != retry {
			t.Errorf("HTTP %d: %+v", code, err)
		}
		if calls != before+1 {
			t.Errorf("HTTP %d: %d requests, want 1", code, calls-before)
		}
	}
	status = http.StatusOK

	// The address is checked when it connects, whatever was checked before.
	before := calls
	if err := post(NewWebhookClient(Allowed{}), srv.URL); err == nil || err.Retry || !strings.Contains(err.Reason, AllowFlag) {
		t.Errorf("a loopback address: %+v", err)
	}
	if err := post(NewWebhookClient(Allowed{}), strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)); err == nil || !strings.Contains(err.Reason, AllowFlag) {
		t.Errorf("a name that leads to loopback: %+v", err)
	}
	if calls != before {
		t.Error("a refused address was contacted")
	}
	if err := post(NewWebhookClient(loopback), srv.URL); err == nil || !err.Retry || !strings.Contains(err.Reason, "certificate") {
		t.Errorf("an untrusted certificate: %+v", err)
	}
	srv.Close()
	if err := post(trusting, srv.URL); err == nil || !err.Retry || !strings.Contains(err.Reason, "refused") {
		t.Errorf("a closed port: %+v", err)
	}
}

func TestWebhookIgnoresProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	tr := NewWebhookClient(Allowed{}).client(route{}).Transport.(*http.Transport)
	if tr.Proxy != nil {
		t.Fatal("the client uses a proxy, behind which it cannot check addresses")
	}
}

// A receiver can have an authority of its own, and ask for a certificate.
func TestWebhookWithTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS12}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()
	loopback, _ := ParseAllowed([]string{"127.0.0.0/8"})
	plain := NewWebhookClient(loopback)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	for name, c := range map[string]struct {
		client *WebhookClient
		works  bool
	}{
		"both":           {plain.WithTLS(roots, srv.TLS.Certificates), true},
		"no certificate": {plain.WithTLS(roots, nil), false},
		"no authority":   {plain.WithTLS(nil, srv.TLS.Certificates), false},
		"the first one":  {plain, false},
	} {
		if _, err := c.client.Post(t.Context(), srv.URL, nil, nil); (err == nil) != c.works {
			t.Errorf("%s: %v", name, err)
		}
	}
}
