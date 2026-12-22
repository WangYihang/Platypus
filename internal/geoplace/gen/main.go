// Command gen builds internal/geoplace/places.tsv.gz: the coordinates of
// the places the ip2region databases name. With -land it also builds the
// land mask the web UI's map draws. `task data:places` downloads the
// inputs and runs it.
//
//	go run ./internal/geoplace/gen -out places.tsv.gz -geonames dir ip2region_v4.xdb ip2region_v6.xdb
//
// All coordinates come from GeoNames (CC BY 4.0). A city is matched by
// name within its province. A province or country is put at the populated
// place nearest to the middle of its population, so that it is on land
// and near where hosts are likely to be.
package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func main() {
	out := flag.String("out", "places.tsv.gz", "output file")
	dir := flag.String("geonames", "", "directory of the GeoNames files")
	missing := flag.Bool("missing", false, "print the places that were not found")
	land := flag.String("land", "", "Natural Earth's zip of land polygons; also writes -land-out")
	landOut := flag.String("land-out", "land.json", "output file of -land")
	flag.Parse()
	err := run(*out, *dir, *missing, flag.Args())
	if err == nil && *land != "" {
		err = writeLand(*land, *landOut)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "geoplace/gen:", err)
		os.Exit(1)
	}
}

func run(out, dir string, missing bool, dbs []string) error {
	if len(dbs) == 0 {
		return errors.New("name at least one xdb file")
	}
	named := map[string]*country{}
	for _, db := range dbs {
		if err := readPlaces(db, named); err != nil {
			return fmt.Errorf("%s: %w", db, err)
		}
	}
	world, err := readGeoNames(dir)
	if err != nil {
		return err
	}
	var table bytes.Buffer
	st := stats{missing: missing}
	for _, code := range slices.Sorted(maps.Keys(named)) {
		st.write(&table, world, code, named[code])
	}
	st.print()
	return writeGzip(out, table.Bytes())
}

func writeGzip(path string, b []byte) error {
	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := w.Write(b); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	fmt.Printf("%s: %d bytes, %d uncompressed\n", path, gz.Len(), len(b))
	return os.WriteFile(path, gz.Bytes(), 0o644) //nolint:gosec // G306: a source file
}

// ---- What the ip2region databases name ----

// country is one country of the databases: its names and, by province
// ("" for none), its cities.
type country struct {
	names     map[string]bool
	provinces map[string]map[string]bool
}

// readPlaces adds the places of an xdb file. Its index is a run of
// segments (first IP, last IP, length and offset of the region string);
// see ip2region's binding for the format.
func readPlaces(path string, into map[string]*country) error {
	b, err := os.ReadFile(path) //nolint:gosec // G304: named by the caller
	if err != nil {
		return err
	}
	if len(b) < 256 {
		return errors.New("not an xdb file")
	}
	first, last := int(binary.LittleEndian.Uint32(b[8:])), int(binary.LittleEndian.Uint32(b[12:]))
	ipLen := 4
	if binary.LittleEndian.Uint16(b[16:]) == 6 {
		ipLen = 16
	}
	seen := map[uint32]bool{}
	for at := first; at <= last; at += 2*ipLen + 6 {
		n := int(binary.LittleEndian.Uint16(b[at+2*ipLen:]))
		ptr := binary.LittleEndian.Uint32(b[at+2*ipLen+2:])
		if seen[ptr] {
			continue
		}
		seen[ptr] = true
		// country|province|city|ISP|ISO code
		f := strings.Split(string(b[ptr:int(ptr)+n]), "|")
		if len(f) != 5 {
			return fmt.Errorf("unknown layout %q", f)
		}
		if len(f[4]) != 2 {
			continue // a reserved range
		}
		if into[f[4]] == nil {
			into[f[4]] = &country{names: map[string]bool{}, provinces: map[string]map[string]bool{}}
		}
		into[f[4]].add(f[0], zeroEmpty(f[1]), zeroEmpty(f[2]))
	}
	return nil
}

func (c *country) add(name, province, city string) {
	c.names[name] = true
	if c.provinces[province] == nil {
		c.provinces[province] = map[string]bool{}
	}
	if city != "" {
		c.provinces[province][city] = true
	}
}

func zeroEmpty(s string) string {
	if s == "0" {
		return ""
	}
	return s
}

// ---- GeoNames ----

type place struct {
	lat, lon   float64
	population int
	admin1     string
	rank       int // of places with one name, the higher is meant
}

// nation is a country of GeoNames.
type nation struct {
	places  []*place
	byName  map[string][]*place
	admin1s map[string]string // name to code
}

// chinaParts are what ip2region has as provinces of CN and GeoNames as
// countries of their own.
var chinaParts = map[string]string{"香港特别行政区": "HK", "澳门特别行政区": "MO", "台湾省": "TW"}

func readGeoNames(dir string) (map[string]*nation, error) {
	world := map[string]*nation{}
	// The full dumps of these add districts, counties and prefectures,
	// which ip2region names and cities500 leaves out.
	for _, name := range []string{"cities500", "CN", "HK", "MO", "TW"} {
		if err := readDump(filepath.Join(dir, name+".zip"), name+".txt", world); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	f, err := os.Open(filepath.Join(dir, "admin1CodesASCII.txt")) //nolint:gosec // G304: named by the caller
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return world, eachLine(f, func(c []string) error {
		code, admin1, _ := strings.Cut(c[0], ".")
		if n := world[code]; n != nil {
			n.nameAdmin1(admin1, c[1], c[2])
		}
		return nil
	})
}

func eachLine(r io.Reader, f func(cols []string) error) error {
	s := bufio.NewScanner(r)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		if err := f(strings.Split(s.Text(), "\t")); err != nil {
			return err
		}
	}
	return s.Err()
}

func (n *nation) nameAdmin1(code string, names ...string) {
	for _, name := range names {
		for _, k := range keys(name) {
			if _, ok := n.admin1s[k]; !ok {
				n.admin1s[k] = code
			}
		}
	}
}

func readDump(zipPath, name string, world map[string]*nation) error {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = z.Close() }()
	r, err := z.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	return eachLine(r, func(c []string) error {
		rank := featureRank(c[6], c[7])
		if rank == 0 {
			return nil
		}
		lat, err := strconv.ParseFloat(c[4], 64)
		if err != nil {
			return err
		}
		lon, err := strconv.ParseFloat(c[5], 64)
		if err != nil {
			return err
		}
		population, _ := strconv.Atoi(c[14])
		n := world[c[8]]
		if n == nil {
			n = &nation{byName: map[string][]*place{}, admin1s: map[string]string{}}
			world[c[8]] = n
		}
		names := append([]string{c[1], c[2]}, strings.Split(c[3], ",")...)
		if c[7] == "ADM1" {
			n.nameAdmin1(c[10], names...)
			return nil
		}
		p := &place{lat: lat, lon: lon, population: population, admin1: c[10], rank: rank}
		n.places = append(n.places, p)
		for k := range uniqueKeys(names) {
			n.byName[k] = append(n.byName[k], p)
		}
		return nil
	})
}

// featureRank orders GeoNames' feature kinds by how likely ip2region
// means them; 0 leaves one out.
func featureRank(class, code string) int {
	switch {
	case class == "P" && (code == "PPLC" || code == "PPLA" || code == "PPLA2"):
		return 4
	case code == "ADM1", code == "ADM2":
		return 3
	case code == "ADM3", class == "P" && code == "PPLA3":
		return 2
	case class == "P" && code != "PPLH" && code != "PPLQ" && code != "PPLW":
		return 1
	}
	return 0
}

// ---- Matching ----

// suffixes name the kind of a place, which one source writes and the
// other does not. Longest first.
var suffixes = []string{
	"特别行政区", "自治区", "自治州", "自治县", "地区", "新区", "林区", "省", "市", "盟", "县", "区", "州",
	"autonomousregion", "administrativeregion", "governorate", "municipality", "department",
	"metropolis", "prefecture", "province", "district", "special", "region", "county", "oblast",
	"parish", "canton", "state", "city", "krai", "kommun", "shi", "ken", "fu",
}

// prefixes are the same, written first.
var prefixes = []string{"cittametropolitanadi", "politischerbezirk", "provinciade", "provinciadi", "gemeente", "cityof", "regionof"}

// letters are Latin letters that do not decompose into a base letter.
var letters = strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "ł", "l", "đ", "d", "ð", "d", "þ", "th", "ı", "i", "ə", "a")

// simplified are the characters in which the names of places in Hong
// Kong, Macau and Taiwan differ between GeoNames and ip2region.
var simplified = strings.NewReplacer("雲", "云", "臺", "台", "東", "东", "縣", "县", "義", "义", "蘭", "兰",
	"園", "园", "蓮", "莲", "門", "门", "灣", "湾", "區", "区", "軍", "军", "將", "将", "島", "岛", "馬", "马", "連", "连")

// keys are the forms name is found by, the exact one first.
func keys(name string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	k := letters.Replace(simplified.Replace(b.String()))
	if k == "" {
		return nil
	}
	short := k
	for _, p := range prefixes {
		short = strings.TrimPrefix(short, p)
	}
	for _, s := range suffixes {
		if cut, ok := strings.CutSuffix(short, s); ok && len([]rune(cut)) >= 2 {
			short = cut
			break
		}
	}
	if short == k || short == "" {
		return []string{k}
	}
	return []string{k, short}
}

func uniqueKeys(names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		for _, k := range keys(n) {
			out[k] = true
		}
	}
	return out
}

// find is the place called name in admin1, or anywhere in the country
// when admin1 is unknown ("") and only one part of it has such a place.
func (n *nation) find(name, admin1 string) *place {
	for _, k := range keys(name) {
		in := n.byName[k]
		if admin1 == "" {
			if len(in) > 0 && !slices.ContainsFunc(in, func(p *place) bool { return p.admin1 != in[0].admin1 }) {
				return prominent(in)
			}
			continue
		}
		in = slices.DeleteFunc(slices.Clone(in), func(p *place) bool { return p.admin1 != admin1 })
		if len(in) > 0 {
			return prominent(in)
		}
	}
	return nil
}

// biggest is the most prominent place called name in the country.
func (n *nation) biggest(name string) *place {
	for _, k := range keys(name) {
		if in := n.byName[k]; len(in) > 0 {
			return prominent(in)
		}
	}
	return nil
}

func prominent(in []*place) *place {
	return slices.MaxFunc(in, func(a, b *place) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.population, b.population))
	})
}

// autonomous is the prefecture or county ip2region calls name for short:
// 迪庆 for 迪庆藏族自治州.
func (n *nation) autonomous(name, admin1 string) *place {
	for _, k := range slices.Sorted(maps.Keys(n.byName)) {
		in := n.byName[k]
		if strings.HasPrefix(k, name) && (strings.HasSuffix(k, "自治州") || strings.HasSuffix(k, "自治县")) && in[0].admin1 == admin1 {
			return in[0]
		}
	}
	return nil
}

// admin1 is the GeoNames code of a province: by its name or, for a
// province it calls otherwise, the part of the country that has most of
// the province's cities.
func (n *nation) admin1(province string, cities map[string]bool) string {
	for _, k := range keys(province) {
		if code, ok := n.admin1s[k]; ok {
			return code
		}
	}
	votes, total := map[string]int{}, 0
	for city := range cities {
		if p := n.find(city, ""); p != nil {
			votes[p.admin1]++
			total++
		}
	}
	for code, v := range votes {
		if v*2 > total && v > 1 {
			return code
		}
	}
	return ""
}

// centre is the populated place nearest to the middle of the population
// of admin1, or of the country for "".
func (n *nation) centre(admin1 string) *place {
	var in []*place
	var x, y, z float64
	for _, p := range n.places {
		if admin1 != "" && p.admin1 != admin1 || p.population == 0 {
			continue
		}
		in = append(in, p)
		px, py, pz := p.vector()
		w := float64(p.population)
		x, y, z = x+w*px, y+w*py, z+w*pz
	}
	if len(in) == 0 {
		return nil
	}
	near := func(p *place) float64 {
		px, py, pz := p.vector()
		return x*px + y*py + z*pz
	}
	return slices.MaxFunc(in, func(a, b *place) int { return cmp.Compare(near(a), near(b)) })
}

func (p *place) vector() (x, y, z float64) {
	lat, lon := p.lat*math.Pi/180, p.lon*math.Pi/180
	return math.Cos(lat) * math.Cos(lon), math.Cos(lat) * math.Sin(lon), math.Sin(lat)
}

// ---- Output ----

type stats struct {
	missing                              bool
	countries, provinces, cities         int
	noCountry, noProvince, noCity, cnAll int
	cnMissing                            int
}

// write adds a country to the table: a line for it, one per province
// (starting with a tab) and one per city of the province above (with
// two). A place without coordinates is left out; its provinces and
// cities are not.
func (s *stats) write(out *bytes.Buffer, world map[string]*nation, code string, c *country) {
	s.countries++
	n := world[code]
	if n == nil {
		n = &nation{}
	}
	at := n.centre("")
	if at == nil {
		s.noCountry++
		s.miss(code, "", "")
	}
	names := append([]string{code}, slices.Sorted(maps.Keys(c.names))...)
	writeLine(out, "", strings.Join(names, "|"), at)
	for _, province := range slices.Sorted(maps.Keys(c.provinces)) {
		s.writeProvince(out, world, n, code, province, c.provinces[province])
	}
}

func (s *stats) writeProvince(out *bytes.Buffer, world map[string]*nation, n *nation, code, province string, cities map[string]bool) {
	var admin1 string
	var at *place
	if part := world[chinaParts[province]]; code == "CN" && part != nil {
		n, at = part, part.centre("")
	} else if province != "" {
		admin1, at = n.province(province, cities)
	}
	if province != "" {
		s.provinces++
		if at == nil {
			s.noProvince++
			s.miss(code, province, "")
		}
	}
	writeLine(out, "\t", province, at)
	for _, city := range slices.Sorted(maps.Keys(cities)) {
		p := n.city(city, province, admin1)
		if p == nil && code == "CN" {
			p = n.autonomous(city, admin1)
		}
		s.countCity(code, p != nil)
		if p == nil {
			s.miss(code, province, city)
			continue
		}
		writeLine(out, "\t\t", city, p)
	}
}

func (s *stats) countCity(code string, found bool) {
	missing := 0
	if !found {
		missing = 1
	}
	s.cities++
	s.noCity += missing
	if code == "CN" {
		s.cnAll++
		s.cnMissing += missing
	}
}

// province finds a province with these cities: its code and its centre.
func (n *nation) province(name string, cities map[string]bool) (admin1 string, at *place) {
	if admin1 = n.admin1(name, cities); admin1 != "" {
		return admin1, n.centre(admin1)
	}
	if at = n.biggest(name); at != nil {
		return at.admin1, at // a city in the place of a province
	}
	return "", nil
}

func (n *nation) city(name, province, admin1 string) *place {
	if p := n.find(name, admin1); p != nil || !slices.Equal(keys(name), keys(province)) {
		return p
	}
	return n.biggest(name) // a capital outside the province named after it
}

// writeLine writes a place with its coordinates in hundredths of a
// degree, about a kilometre.
func writeLine(out *bytes.Buffer, indent, name string, p *place) {
	out.WriteString(indent + name)
	if p != nil {
		fmt.Fprintf(out, "\t%d\t%d", int(math.Round(p.lat*100)), int(math.Round(p.lon*100)))
	}
	out.WriteByte('\n')
}

func (s *stats) miss(place ...string) {
	if s.missing {
		fmt.Println("missing:", strings.Join(place, "|"))
	}
}

func (s *stats) print() {
	line := func(what string, all, missing int) {
		fmt.Printf("%s: %d of %d found (%.1f%%)\n", what, all-missing, all, 100*float64(all-missing)/float64(max(all, 1)))
	}
	line("countries", s.countries, s.noCountry)
	line("provinces", s.provinces, s.noProvince)
	line("cities", s.cities, s.noCity)
	line("cities in CN", s.cnAll, s.cnMissing)
}
