package networksecurity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

var now = time.Unix(1_800_000_000, 0)

func read(t *testing.T, kind, raw string) *storage.AuditItem {
	t.Helper()
	it, err := Items[kind](json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func listener(t *testing.T, proto, address string, port int, programs ...string) *storage.AuditItem {
	t.Helper()
	have := []Program{}
	for _, name := range programs {
		have = append(have, Program{Name: name, User: "root"})
	}
	names, _ := json.Marshal(have)
	return read(t, TypeListener, fmt.Sprintf(`{"proto":%q,"address":%q,"port":%d,"programs":%s}`, proto, address, port, names))
}

// flags are the findings without the category, with their severity.
func flags(items []*storage.AuditItem) string {
	var out []string
	for _, f := range Evaluate(items) {
		out = append(out, strings.TrimPrefix(f.CheckID, Category+".")+" "+f.Severity)
	}
	return strings.Join(out, ", ")
}

func TestAddress(t *testing.T) {
	for in, want := range map[string][2]string{
		"0.0.0.0": {"0.0.0.0", ScopeAll}, "0:0:0:0:0:0:0:0": {"::", ScopeAll}, "127.0.0.53": {"127.0.0.53", ScopeLoopback},
		"0:0:0:0:0:ffff:a00:1": {"10.0.0.1", ScopePrivate}, "fe80:0:0:0:0:0:0:1": {"fe80::1", ScopeLinkLocal}, "fd00::1": {"fd00::1", ScopePrivate},
		"100.100.2.136": {"100.100.2.136", ScopePrivate}, "169.254.169.253": {"169.254.169.253", ScopeLinkLocal},
		"9.9.9.9": {"9.9.9.9", ScopePublic}, "2001:db8:0:0:0:0:0:1": {"2001:db8::1", ScopePublic}, "ns.example": {"ns.example", ""},
	} {
		if a, s := address(in); a != want[0] || s != want[1] {
			t.Errorf("address(%s) = %s, %q", in, a, s)
		}
	}
}

// What a service means depends on who reaches it and on the firewall.
func TestFirewallAndServices(t *testing.T) {
	const redis = "data_service_exposed high"
	for name, c := range map[string]struct {
		v4, v6, address, want string
		program               string
		publicIPv6            bool
	}{
		"nothing filters":       {v4: Open, v6: Open, address: "0.0.0.0", want: redis + ", no_firewall medium"},
		"no tool":               {v4: NoTool, v6: NoTool, address: "0.0.0.0", want: redis + ", no_firewall medium"},
		"not known":             {v4: Unknown, v6: Unknown, address: "0.0.0.0", want: redis},
		"some of it":            {v4: Partial, v6: Open, address: "10.0.0.1", want: redis + ", firewall_allows_the_rest low"},
		"dropped":               {v4: DefaultDeny, v6: Open, address: "0.0.0.0", want: "data_service_exposed medium"},
		"published by Docker":   {v4: DefaultDeny, v6: DefaultDeny, address: "0.0.0.0", program: "docker-proxy", want: redis},
		"both families, one":    {v4: DefaultDeny, v6: Open, address: "::", publicIPv6: true, want: redis + ", ipv6_not_filtered medium"},
		"both families, both":   {v4: DefaultDeny, v6: DefaultDeny, address: "::", publicIPv6: true, want: "data_service_exposed medium"},
		"only this host":        {v4: Open, v6: Open, address: "127.0.0.1", want: ""},
		"only this link":        {v4: Open, v6: Open, address: "fe80::1", want: ""},
		"no address to come to": {v4: DefaultDeny, v6: Open, address: "2001:db8::1", want: redis},
	} {
		items := []*storage.AuditItem{listener(t, "tcp", c.address, 6379, c.program)}
		if c.publicIPv6 {
			items = append(items, read(t, TypeSetting, `{"name":"ipv6","value":"global address","path":"/proc/net/if_inet6"}`))
		}
		items = Complete(items, []Firewall{{Family: "ipv4", State: c.v4}, {Family: "ipv6", State: c.v6}}, now)
		if got := flags(items); got != c.want {
			t.Errorf("%s: %q; want %q", name, got, c.want)
		}
		if items[0].Type != TypeFirewall {
			t.Errorf("%s: the firewall is not first", name)
		}
	}
	if got := flags(Complete([]*storage.AuditItem{listener(t, "udp", "0.0.0.0", 40000)}, []Firewall{{Family: "ipv4", State: Open}}, now)); got != "" {
		t.Errorf("a UDP client: %q", got)
	}
	items := Complete([]*storage.AuditItem{listener(t, "tcp6", "::", 3306, "mysqld"), listener(t, "tcp", "0.0.0.0", 23)}, nil, now)
	if got := flags(items); got != "database_exposed medium, cleartext_service_exposed medium" {
		t.Errorf("got %q", got)
	}
	if e := Evaluate(items)[0].Evidence; e != "tcp6 [::]:3306, the port of MySQL, open in mysqld as root" {
		t.Errorf("evidence = %q", e)
	}
}

func TestResolver(t *testing.T) {
	items := Complete([]*storage.AuditItem{
		read(t, TypeResolver, `{"address":"8.8.8.8","path":"/etc/resolv.conf","line":1}`),
		read(t, TypeResolver, `{"address":"10.0.0.2","path":"/etc/resolv.conf","line":2}`),
		read(t, TypeResolver, `{"address":"198.18.0.1","path":"/etc/resolv.conf","line":3}`),
		read(t, TypeResolverFile, `{"path":"/etc/resolv.conf","mode":438,"uid":0}`),
	}, nil, now)
	if got := flags(items); got != "resolver_file_writable high, resolver_unknown low" {
		t.Errorf("got %q", got)
	}
	if e := Evaluate(items)[1].Evidence; e != "198.18.0.1 in /etc/resolv.conf:3" {
		t.Errorf("evidence = %q", e)
	}
	if op := items[0].Item.(*Item).Resolver.Operator; op != "Google" {
		t.Errorf("operator = %q", op)
	}
}

// certificate signs one with key, or with that of an authority.
func certificate(t *testing.T, bits int, start, end time.Duration, sha1 bool) *storage.AuditItem {
	t.Helper()
	ca, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var public any = &ca.PublicKey
	if bits > 0 {
		key, err := rsa.GenerateKey(rand.Reader, bits)
		if err != nil {
			t.Fatal(err)
		}
		public = &key.PublicKey
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "a.example"}, NotBefore: now.Add(start), NotAfter: now.Add(end),
		DNSNames: slices.Repeat([]string{"a.example"}, maxNames), IPAddresses: []net.IP{net.IPv4(192, 0, 2, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, &x509.Certificate{Subject: pkix.Name{CommonName: "CA"}}, public, ca)
	if err != nil {
		t.Fatal(err)
	}
	it := read(t, TypeCertificate, fmt.Sprintf(`{"path":"/etc/ssl/a.pem","der":%q,"more":1}`, base64.StdEncoding.EncodeToString(der)))
	if sha1 { // Go no longer signs with it.
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		parsed.SignatureAlgorithm = x509.ECDSAWithSHA1
		it.Item.(*Item).Certificate.fill(parsed)
	}
	return it
}

func TestCertificates(t *testing.T) {
	t.Setenv("GODEBUG", "rsa1024min=0")
	const d = 24 * time.Hour
	for name, c := range map[string]struct {
		bits       int
		start, end time.Duration
		sha1       bool
		want       string
	}{
		"fine":              {end: 60 * d, start: -30 * d},
		"fine and short":    {start: -3 * d, end: 4 * d},
		"expired":           {start: -90 * d, end: -1, want: "certificate_expired medium"},
		"soon":              {start: -340 * d, end: 25 * d, want: "certificate_expires_soon low"},
		"very soon":         {start: -80 * d, end: 10 * d, want: "certificate_expires_soon medium"},
		"a short one, soon": {start: -6 * d, end: d, want: "certificate_expires_soon medium"},
		"small key":         {bits: 1024, start: -d, end: 90 * d, want: "weak_certificate medium"},
		"good key":          {bits: 2048, start: -d, end: 90 * d},
		"SHA-1":             {start: -d, end: 90 * d, sha1: true, want: "weak_certificate medium"},
	} {
		it := certificate(t, c.bits, c.start, c.end, c.sha1)
		if got := flags(Complete([]*storage.AuditItem{it}, nil, now)); got != c.want {
			t.Errorf("%s: %q; want %q", name, got, c.want)
		}
	}
	got := certificate(t, 0, -30*d, 60*d, false).Item.(*Item).Certificate
	if got.Subject != "CN=a.example" || got.Issuer != "CN=CA" || got.SelfSigned || got.Key != "ECDSA P-256" || got.More != 1 || got.NamesTotal != maxNames+1 || len(got.Names) != maxNames {
		t.Errorf("certificate = %+v", got)
	}
	for _, der := range []string{"QUJD", "?", ""} {
		it := read(t, TypeCertificate, fmt.Sprintf(`{"path":"/x.pem","der":%q}`, der))
		if it.Item.(*Item).Certificate.Error == "" || flags(Complete([]*storage.AuditItem{it}, nil, now)) != "" {
			t.Errorf("%q: %+v", der, it.Item)
		}
	}
	if _, err := Items[TypeCertificate](json.RawMessage(`[]`)); err == nil {
		t.Error("no item: no error")
	}
}

func TestOrderAndTexts(t *testing.T) {
	items := Complete([]*storage.AuditItem{
		certificate(t, 0, -48*time.Hour, 200*24*time.Hour, false), certificate(t, 0, -48*time.Hour, 100*24*time.Hour, false),
		read(t, TypeSetting, `{"name":"DNSSEC","value":"no","path":"/p","line":1}`),
		listener(t, "tcp", "127.0.0.1", 1), listener(t, "tcp", "0.0.0.0", 443, "nginx"), listener(t, "tcp", "0.0.0.0", 22, "sshd"),
	}, nil, now)
	var got []string
	for _, it := range items {
		got = append(got, strings.SplitN(it.Name, " a.example", 2)[0])
		for _, s := range it.Item.(*Item).Texts() {
			*s = "cut"
		}
	}
	want := []string{"tcp 0.0.0.0:22 sshd root", "tcp 0.0.0.0:443 nginx root", "tcp 127.0.0.1:1", "DNSSEC", "/etc/ssl/a.pem CN=a.example", "/etc/ssl/a.pem CN=a.example"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %q", got)
	}
	if a, b := items[4].Item.(*Item).Certificate, items[5].Item.(*Item).Certificate; a.NotAfterUnix > b.NotAfterUnix || a.Names[99] != "cut" {
		t.Errorf("certificates = %+v, %+v", a, b)
	}
}

// Each flag this package sets has a rule.
func TestFlagsHaveRules(t *testing.T) {
	used := []string{noFirewall, ipv6NotFiltered, firewallAllowsRest, certificateExpired, certificateExpiresSoon, weakCertificate, resolverFileWritable, resolverUnknown}
	for _, s := range services {
		if s.flag != plain && !slices.Contains(used, s.flag) {
			used = append(used, s.flag)
		}
	}
	have := rules.Flags()
	slices.Sort(used)
	slices.Sort(have)
	if !slices.Equal(used, have) {
		t.Errorf("used %v, rules %v", used, have)
	}
}
