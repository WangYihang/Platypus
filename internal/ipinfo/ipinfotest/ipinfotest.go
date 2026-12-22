// Package ipinfotest gives tests a small location database, so that they
// need not download the real one.
package ipinfotest

import (
	"encoding/binary"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"

	"github.com/WangYihang/Platypus/internal/ipinfo"
)

// Install makes ipinfo look IPv4 addresses up in regions, which maps
// networks of at most a /16 to ip2region's region strings, such as
// "203.0.113.0/24": "中国|江苏省|苏州市|电信|CN". With no regions there is
// no database at all.
func Install(tb testing.TB, regions map[string]string) {
	tb.Helper()
	dir := tb.TempDir()
	// Hides the databases a developer has downloaded.
	tb.Setenv("XDG_DATA_HOME", dir)
	if len(regions) > 0 {
		if err := os.WriteFile(filepath.Join(dir, ipinfo.Filenames()[0]), build(regions), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	ipinfo.SetDataDir(dir)
	tb.Cleanup(func() { ipinfo.SetDataDir("") })
}

// build writes an IPv4 xdb file: a header, an index by the first two
// bytes of an address, the region strings, and the segments (first and
// last address, length and offset of the region) in order.
func build(regions map[string]string) []byte {
	nets := make([]netip.Prefix, 0, len(regions))
	for n := range regions {
		nets = append(nets, netip.MustParsePrefix(n).Masked())
	}
	slices.SortFunc(nets, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })

	le := binary.LittleEndian
	const vectors = xdb.HeaderInfoLength
	b := make([]byte, vectors+xdb.VectorIndexRows*xdb.VectorIndexCols*xdb.VectorIndexSize)
	at := map[string]int{}
	for _, region := range slices.Sorted(maps.Values(regions)) {
		at[region] = len(b)
		b = append(b, region...)
	}
	le.PutUint16(b[0:], 3) // structure version
	le.PutUint32(b[8:], uint32(len(b)))
	le.PutUint32(b[12:], uint32(len(b)+(len(nets)-1)*xdb.IPv4.SegmentIndexSize))
	le.PutUint16(b[16:], uint16(xdb.IPv4.Id))
	le.PutUint16(b[18:], 4)
	for _, n := range nets {
		region := regions[n.String()]
		ip := n.Addr().As4()
		first := binary.BigEndian.Uint32(ip[:])
		cell := vectors + (int(ip[0])*xdb.VectorIndexCols+int(ip[1]))*xdb.VectorIndexSize
		if le.Uint32(b[cell:]) == 0 {
			le.PutUint32(b[cell:], uint32(len(b)))
		}
		le.PutUint32(b[cell+4:], uint32(len(b)))
		b = le.AppendUint32(b, first)
		b = le.AppendUint32(b, first|(1<<(32-n.Bits())-1))
		b = le.AppendUint16(b, uint16(len(region)))
		b = le.AppendUint32(b, uint32(at[region]))
	}
	return b
}
