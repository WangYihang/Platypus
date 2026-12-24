package neighbours

import (
	"slices"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestItems(t *testing.T) {
	items, invalid := Items([]*v2pb.Neighbour{
		{Mac: "52:54:00:AA:00:01", Address: "::ffff:192.0.2.1", Interface: "eth0", AgeSeconds: 10},
		{Mac: "52:54:00:aa:00:01", Address: "2001:db8::1", Interface: "eth0", AgeSeconds: 20, Router: true},
		{Mac: "52:54:00:aa:00:01", Address: "192.0.2.1", Interface: "eth1", AgeSeconds: 5},
		{Mac: "52:54:00:aa:00:01:02:03", Address: "192.0.2.1", Interface: "eth1"},
		{Mac: "52:54:00:aa:00:02", Address: "somewhere", Interface: "eth1"},
	}, 1000)
	if len(items) != 2 || invalid != 2 || items[0].Name != "52:54:00:aa:00:01 192.0.2.1 2001:db8::1" {
		t.Fatalf("%d items, %d invalid: %+v", len(items), invalid, items[0])
	}
	if n := items[0].Item.(*Neighbour); !n.Router || n.LastSeenUnix != 990 || n.Addresses[1].LastSeenUnix != 980 {
		t.Errorf("neighbour = %+v", n)
	}
	seen := Seen(items)
	if len(seen) != 1 || !seen[0].Router || seen[0].SeenUnix != 995 || len(seen[0].Addresses) != 2 || seen[0].Addresses[0].LastSeenUnix != 995 {
		t.Errorf("seen = %+v", seen)
	}
}

func TestOwnAddresses(t *testing.T) {
	got := OwnAddresses([]*v2pb.NetworkInterface{
		{Name: "eth0", Mac: "52:54:00:AA:00:01", Addrs: []string{"192.0.2.1/24", "fe80::1/64", "2001:db8::1/64", "nonsense"}, Outside: true},
		{Name: "wg0", Addrs: []string{"198.51.100.1/32"}, Outside: true},
		{Name: "docker0", Mac: "02:42:00:00:00:01", Addrs: []string{"172.17.0.1/16"}},
	})
	if want := []string{"52:54:00:aa:00:01", "192.0.2.1", "2001:db8::1", "198.51.100.1"}; !slices.Equal(got, want) {
		t.Errorf("addresses = %v, want %v", got, want)
	}
}

func TestMadeUp(t *testing.T) {
	for mac, want := range map[string]bool{"02:42:ac:11:00:02": true, "00:1b:21:00:00:01": false, "": false} {
		if MadeUp(mac) != want {
			t.Errorf("MadeUp(%q) = %v", mac, !want)
		}
	}
}
