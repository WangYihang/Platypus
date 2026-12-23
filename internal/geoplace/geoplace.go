// Package geoplace tells where on the map the places are that the
// ip2region databases name (see internal/ipinfo).
//
// The table in places.tsv.gz is built by ./gen from GeoNames
// (https://www.geonames.org, CC BY 4.0); see THIRD_PARTY_NOTICES.md.
package geoplace

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/WangYihang/Platypus/internal/ipinfo"
)

// Precision is how closely a place is known.
type Precision string

// Precisions, the closest first.
const (
	City     Precision = "city"
	Province Precision = "province"
	Country  Precision = "country"
)

// Place is a place with its coordinates. Province and City are empty
// below its precision.
type Place struct {
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Province    string `json:"province,omitempty"`
	City        string `json:"city,omitempty"`
	// What is known of the place; its coordinates are of that.
	Precision Precision `json:"precision"`
	Lat       float64   `json:"lat"`
	Lon       float64   `json:"lon"`
}

// ID names the place: the same place has the same id across requests
// and servers.
func (p Place) ID() string { return key(p.CountryCode, p.Province, p.City) }

func key(code, province, city string) string { return code + "|" + province + "|" + city }

//go:embed places.tsv.gz
var packed []byte

type table struct {
	places map[string]Place
	codes  map[string]string // country name to ISO code
}

// load unpacks the table when a place is first asked for.
var load = sync.OnceValue(func() *table {
	t, err := parse(packed)
	if err != nil {
		panic("geoplace: embedded table: " + err.Error())
	}
	return t
})

// Locate is the closest place known for an address: its city, else its
// province, else its country.
func Locate(info ipinfo.Info) (Place, bool) {
	if info.Country == "" {
		return Place{}, false
	}
	t := load()
	code := info.CountryCode
	if code == "" {
		code = t.codes[info.Country]
	}
	for _, k := range []string{key(code, info.Province, info.City), key(code, info.Province, ""), key(code, "", "")} {
		if p, ok := t.places[k]; ok {
			return p, true
		}
	}
	return Place{}, false
}

// parse reads the table: a line per country (its ISO code and names,
// separated by "|"), per province of the country above (after a tab) and
// per city of the province above (after two), each followed by its
// latitude and longitude in hundredths of a degree if they are known.
func parse(gz []byte) (*table, error) {
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	t := &table{places: map[string]Place{}, codes: map[string]string{}}
	var at Place
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSuffix(line, "\n")
		name := strings.TrimLeft(line, "\t")
		depth := len(line) - len(name)
		name, coords, located := strings.Cut(name, "\t")
		switch depth {
		case 0:
			names := strings.Split(name, "|")
			for _, n := range names[1:] {
				t.codes[n] = names[0]
			}
			at = Place{CountryCode: names[0], Country: names[1], Precision: Country}
		case 1:
			at.Province, at.City, at.Precision = name, "", Province
		default:
			at.City, at.Precision = name, City
		}
		if !located {
			continue
		}
		if at.Lat, at.Lon, err = parseCoords(coords); err != nil {
			return nil, fmt.Errorf("%q: %w", line, err)
		}
		t.places[at.ID()] = at
	}
	return t, nil
}

func parseCoords(s string) (lat, lon float64, err error) {
	a, b, _ := strings.Cut(s, "\t")
	y, err := strconv.Atoi(a)
	if err != nil {
		return 0, 0, err
	}
	x, err := strconv.Atoi(b)
	if err != nil {
		return 0, 0, err
	}
	return float64(y) / 100, float64(x) / 100, nil
}
