package geoplace

import (
	"math"
	"testing"

	"github.com/WangYihang/Platypus/internal/ipinfo"
)

func TestLocate(t *testing.T) {
	suzhou := ipinfo.Info{Country: "中国", CountryCode: "CN", Province: "江苏省", City: "苏州市"}
	for _, tc := range []struct {
		name      string
		info      ipinfo.Info
		id        string
		precision Precision
		lat, lon  float64 // within a degree
	}{
		{"city", suzhou, "CN|江苏省|苏州市", City, 31.3, 120.6},
		{"no country code", ipinfo.Info{Country: "中国", Province: "江苏省", City: "苏州市"}, "CN|江苏省|苏州市", City, 31.3, 120.6},
		{"unknown city", ipinfo.Info{Country: "中国", CountryCode: "CN", Province: "江苏省", City: "?"}, "CN|江苏省|", Province, 32.4, 119.6},
		{"unknown province", ipinfo.Info{Country: "Japan", CountryCode: "JP", Province: "?", City: "Osaka"}, "JP||", Country, 35.5, 137.2},
		{"abroad", ipinfo.Info{Country: "Germany", CountryCode: "DE", Province: "Hesse", City: "Frankfurt am Main"}, "DE|Hesse|Frankfurt am Main", City, 50.1, 8.7},
	} {
		p, ok := Locate(tc.info)
		if !ok || p.ID() != tc.id || p.Precision != tc.precision || math.Abs(p.Lat-tc.lat) > 1 || math.Abs(p.Lon-tc.lon) > 1 {
			t.Errorf("%s: got %+v %v, want %s near %v, %v", tc.name, p, ok, tc.id, tc.lat, tc.lon)
		}
	}
	for _, info := range []ipinfo.Info{{}, {Country: "Atlantis"}, {Country: "Atlantis", CountryCode: "XX"}} {
		if p, ok := Locate(info); ok {
			t.Errorf("%+v is at %+v, want nowhere", info, p)
		}
	}
}

// Every place is on the earth, and names what its precision says.
func TestTable(t *testing.T) {
	places := load().places
	if len(places) < 40_000 {
		t.Fatalf("%d places", len(places))
	}
	for id, p := range places {
		if math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 || p.Country == "" ||
			(p.City != "") != (p.Precision == City) {
			t.Fatalf("%s: %+v", id, p)
		}
	}
}

func BenchmarkLoad(b *testing.B) {
	for b.Loop() {
		if _, err := parse(packed); err != nil {
			b.Fatal(err)
		}
	}
}
