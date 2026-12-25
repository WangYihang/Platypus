package publicip

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// world is the network of a host in a test.
type world struct {
	*Finder
	answers map[string]string // by "udp4 server" or website
	direct  bool
	server  string
	v4, v6  string
	clock   time.Time

	mu    sync.Mutex
	asked []string
}

func newWorld() *world {
	w := &world{direct: true, server: "server:9443", v4: "10.0.0.5", clock: time.Unix(1000, 0), answers: map[string]string{}}
	w.Finder = New(func() string { return w.server }, func() bool { return w.direct })
	w.now = func() time.Time { return w.clock }
	w.local = func(v6 bool) string {
		if v6 {
			return w.v6
		}
		return w.v4
	}
	w.stun = func(_ context.Context, network, server string) (netip.AddrPort, error) {
		a, err := w.ask(network + " " + server)
		return netip.AddrPortFrom(a, 1), err
	}
	w.website = func(_ context.Context, url, _ string) netip.Addr {
		a, _ := w.ask(strings.TrimPrefix(url, "https://"))
		return a
	}
	return w
}

func (w *world) ask(what string) (netip.Addr, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, what)
	if a, ok := w.answers[what]; ok {
		return netip.MustParseAddr(a), nil
	}
	return netip.Addr{}, errors.New("silence")
}

// find returns the addresses, and who was asked, as text.
func (w *world) find(t *testing.T, from *v2pb.PublicAddressSources) (found, asked string) {
	t.Helper()
	w.asked = nil
	var out []string
	for _, a := range w.Find(t.Context(), from) {
		out = append(out, strings.TrimSpace(a.GetIp()+" "+a.GetSource()+" "+a.GetBy()))
	}
	slices.Sort(w.asked)
	return strings.Join(out, ", "), strings.Join(w.asked, ", ")
}

func TestOrder(t *testing.T) {
	const own, other = "udp4 server:9443", "udp4 other:3478"
	for name, c := range map[string]struct {
		from        *v2pb.PublicAddressSources
		answers     map[string]string
		indirect    bool
		v6          string
		want, asked string
	}{
		"old server": {
			answers: map[string]string{"api.ipify.org": "198.51.100.7"},
			want:    "198.51.100.7 website api.ipify.org", asked: "api.ipify.org",
		},
		"seen by the server": {
			from: &v2pb.PublicAddressSources{Seen: new("198.51.100.7")},
			want: "198.51.100.7 link",
		},
		"several exits": {
			from:    &v2pb.PublicAddressSources{Seen: new("198.51.100.7"), Stun: true, StunServers: []string{"other:3478"}},
			answers: map[string]string{own: "198.51.100.7", other: "203.0.113.9"},
			want:    "198.51.100.7 link, 203.0.113.9 stun other:3478", asked: other + ", " + own,
		},
		"behind another host": {
			from:    &v2pb.PublicAddressSources{Seen: new("198.51.100.7"), Stun: true, StunPort: 3478},
			answers: map[string]string{"udp4 server:3478": "203.0.113.9"}, indirect: true,
			want: "203.0.113.9 stun", asked: "udp4 server:3478",
		},
		"UDP closed": {
			from:    &v2pb.PublicAddressSources{Seen: new(""), Stun: true},
			answers: map[string]string{"v4.ident.me": "198.51.100.7"},
			want:    "198.51.100.7 website v4.ident.me", asked: "api.ipify.org, " + own + ", v4.ident.me",
		},
		"server in the same network, websites off": {
			from:    &v2pb.PublicAddressSources{Seen: new(""), Stun: true, NoWebsites: true},
			answers: map[string]string{own: "10.0.0.5"},
			asked:   own,
		},
		"each family for itself": {
			from:    &v2pb.PublicAddressSources{Seen: new("198.51.100.7")},
			answers: map[string]string{"api6.ipify.org": "2001:db8::7"}, v6: "2001:db8::7",
			want: "198.51.100.7 link, 2001:db8::7 website api6.ipify.org", asked: "api6.ipify.org",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.answers, w.direct, w.v6 = c.answers, !c.indirect, c.v6
			if found, asked := w.find(t, c.from); found != c.want || asked != c.asked {
				t.Errorf("found %q; want %q\nasked %q; want %q", found, c.want, asked, c.asked)
			}
		})
	}
}

func TestWhenAsked(t *testing.T) {
	w := newWorld()
	const own, site = "udp4 server:9443", "api.ipify.org"
	w.answers[site] = "198.51.100.7"
	link := &v2pb.PublicAddressSources{Seen: new(""), Stun: true}
	page := &v2pb.PublicAddressSources{Stun: true}
	step := func(name string, from *v2pb.PublicAddressSources, want string) {
		t.Helper()
		if _, asked := w.find(t, from); asked != want {
			t.Errorf("%s: asked %q; want %q", name, asked, want)
		}
	}
	step("first link", link, site+", "+own)
	step("at once again", page, "")
	w.clock = w.clock.Add(fresh)
	step("5 minutes later, the server was silent", page, site)
	w.v4 = "10.9.9.9"
	step("another network", page, site+", "+own)
	w.clock = w.clock.Add(fresh)
	step("another link", link, site+", "+own)
	w.clock = w.clock.Add(silentFor)
	step("an hour later", page, site+", "+own)
	step("setting changed", &v2pb.PublicAddressSources{Stun: true, NoWebsites: true}, own)
}

// One failure does not make the page forget the address.
func TestKeepsOldAddress(t *testing.T) {
	w := newWorld()
	w.answers["api.ipify.org"] = "198.51.100.7"
	w.find(t, nil)
	clear(w.answers)
	w.clock = w.clock.Add(fresh)
	if found, _ := w.find(t, nil); found != "198.51.100.7 website api.ipify.org" {
		t.Errorf("found %q", found)
	}
	w.clock = w.clock.Add(freshNone)
	if _, asked := w.find(t, nil); asked == "" {
		t.Error("not asked again soon after a failure")
	}
}

func TestPublic(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1": true,
		"10.0.0.5": false, "100.64.3.4": false, "169.254.1.1": false, "127.0.0.1": false, "0.1.2.3": false,
		"192.0.0.8": false, "198.19.0.1": false, "240.0.0.1": false, "255.255.255.255": false,
		"fd00::1": false, "fe80::1": false, "64:ff9b::808:808": false, "::1": false,
	} {
		if got := public(netip.MustParseAddr(ip)); got != want {
			t.Errorf("public(%s) = %v", ip, got)
		}
	}
}

// The agent of a server with a new address asks there, and at once.
func TestTheServerGetsANewAddress(t *testing.T) {
	w := newWorld()
	from := &v2pb.PublicAddressSources{Stun: true}
	w.answers["udp4 server:9443"], w.answers["udp4 new:443"] = "198.51.100.7", "198.51.100.7"
	w.find(t, from)
	w.server = "new:443"
	if _, asked := w.find(t, from); asked != "udp4 new:443" {
		t.Errorf("asked %q", asked)
	}
}
