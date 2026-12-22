// Package ipinfo enriches a bare IP address with cheap-to-derive
// metadata: address class (private / loopback / link-local), IP
// version, and best-effort geo / ISP attribution from an ip2region
// xdb dataset loaded at runtime.
//
// Resolution order for the v4 / v6 xdb files:
//
//  1. Env override — PLATYPUS_IP2REGION_V4_XDB / PLATYPUS_IP2REGION_V6_XDB
//  2. <exec dir>/data/ip2region_v{4,6}.xdb — what release tarballs ship
//  3. <data-dir>/geo/ip2region_v{4,6}.xdb — the server's own copy,
//     downloaded (checksum + signature verified) from the GitHub
//     Release on first start, or unpacked from a "full" build
//  4. $XDG_DATA_HOME/platypus/ip2region_v{4,6}.xdb (or ~/.local/share/...)
//  5. ./data/ip2region_v{4,6}.xdb — dev-tree convenience
//
// First file that exists and parses wins. A missing / malformed file
// degrades to "classification only" — the IP still gets a version /
// private / loopback verdict, but country / ISP / city stay empty.
// IPv6 enrichment is opt-in: drop a v6 xdb in any of the search
// paths to turn it on.
package ipinfo

import (
	"container/list"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	envV4Override = "PLATYPUS_IP2REGION_V4_XDB"
	envV6Override = "PLATYPUS_IP2REGION_V6_XDB"
	v4Filename    = "ip2region_v4.xdb"
	v6Filename    = "ip2region_v6.xdb"
)

// Info is the enriched description we hand back for an IP. Empty
// strings on the geo fields mean "unknown / not looked up" — the
// caller decides whether to omit them in the rendered UI.
type Info struct {
	IP         string `json:"ip"`
	Version    int    `json:"version,omitempty"` // 4 or 6; 0 when unparseable
	IsPrivate  bool   `json:"is_private,omitempty"`
	IsLoopback bool   `json:"is_loopback,omitempty"`
	Country    string `json:"country,omitempty"`
	// CountryCode is the ISO 3166 code; older datasets have none.
	CountryCode string `json:"country_code,omitempty"`
	Province    string `json:"province,omitempty"`
	City        string `json:"city,omitempty"`
	ISP         string `json:"isp,omitempty"`
}

// dataset is one lazily opened xdb file. mu guards the load and every
// Search (xdb.Searcher isn't safe for parallel access); s is nil when
// no file was found.
type dataset struct {
	version  *xdb.Version
	envVar   string
	filename string

	mu     sync.Mutex
	loaded bool
	s      *xdb.Searcher
}

func (d *dataset) search(ip string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.loaded {
		d.s = loadSearcher(d.version, d.envVar, d.filename)
		d.loaded = true
	}
	if d.s == nil {
		return "", false
	}
	r, err := d.s.Search(ip)
	if err != nil || r == "" {
		return "", false
	}
	return r, true
}

// reset drops the open searcher so the next lookup resolves the path
// again (after SetDataDir, or once a download has landed).
func (d *dataset) reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.s != nil {
		d.s.Close()
	}
	d.s, d.loaded = nil, false
}

var (
	v4 = &dataset{version: xdb.IPv4, envVar: envV4Override, filename: v4Filename}
	v6 = &dataset{version: xdb.IPv6, envVar: envV6Override, filename: v6Filename}

	// dataDir is the server's own copy (<data-dir>/geo), searched after
	// the env override and <exec dir>/data. Set by SetDataDir.
	dataDirMu sync.RWMutex
	dataDir   string

	// generation counts the reloads; see Generation.
	generation atomic.Int64

	// The host map looks up every host of a project at once; a cache
	// that holds a large fleet makes the next time cheap.
	cache = newLRU(8192)
)

// Filenames lists the xdb files, v4 first, as published in releases.
func Filenames() []string { return []string{v4Filename, v6Filename} }

// SetDataDir adds dir (the server's <data-dir>/geo) to the search path
// and reloads both datasets, so a file downloaded there at runtime is
// picked up without a restart. Cached lookups are dropped.
func SetDataDir(dir string) {
	dataDirMu.Lock()
	dataDir = dir
	dataDirMu.Unlock()
	v4.reset()
	v6.reset()
	cache.clear()
	generation.Add(1)
}

// Generation changes whenever lookups may answer differently than
// before: when a database was installed.
func Generation() int64 { return generation.Load() }

// Available reports which datasets resolve to a file on disk.
func Available() (haveV4, haveV6 bool) {
	return resolveXDBPath(envV4Override, v4Filename) != "", resolveXDBPath(envV6Override, v6Filename) != ""
}

// loadSearcher resolves the xdb path for the given IP version and
// opens it via xdb.NewWithFileOnly so we don't slurp the whole file
// (especially the 36 MB v6 dataset) into memory. Missing / malformed
// files log once and leave the returned searcher nil; callers must
// nil-check.
func loadSearcher(version *xdb.Version, envVar, filename string) *xdb.Searcher {
	path := resolveXDBPath(envVar, filename)
	if path == "" {
		log.L.Info("ipinfo.xdb_not_found",
			"version", version.Name,
			"hint", "set "+envVar+" or place "+filename+" next to the binary",
		)
		return nil
	}
	s, err := xdb.NewWithFileOnly(version, path)
	if err != nil {
		log.L.Warn("ipinfo.xdb_load_failed",
			"version", version.Name,
			"path", path,
			"error", err.Error(),
		)
		return nil
	}
	log.L.Info("ipinfo.xdb_loaded", "version", version.Name, "path", path)
	return s
}

// resolveXDBPath walks the standard search paths and returns the
// first one that exists.
func resolveXDBPath(envVar, filename string) string {
	if v := strings.TrimSpace(os.Getenv(envVar)); v != "" {
		if fileExists(v) {
			return v
		}
	}
	candidates := []string{}
	if execPath, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(execPath), "data", filename))
	}
	dataDirMu.RLock()
	if dataDir != "" {
		candidates = append(candidates, filepath.Join(dataDir, filename))
	}
	dataDirMu.RUnlock()
	if dataHome := os.Getenv("XDG_DATA_HOME"); dataHome != "" {
		candidates = append(candidates, filepath.Join(dataHome, "platypus", filename))
	} else if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "share", "platypus", filename))
	}
	candidates = append(candidates, filepath.Join("data", filename))

	for _, p := range candidates {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func fileExists(p string) bool {
	// p comes from a fixed candidate list plus an operator-set env
	// override — no remote input reaches it.
	st, err := os.Stat(p) //nolint:gosec // G703: fixed candidates + operator env
	return err == nil && !st.IsDir()
}

// Public is the address a host has on the internet, with its Info: the
// first of the addresses known of it that is neither private nor loopback.
// Callers give the ones its agent found out, IPv4 first, then the one its
// link comes from. The web UI goes by the same rule (publicAddress in
// desktop/frontend/src/lib/ipinfo.ts).
func Public(addrs ...string) (addr string, info Info) {
	for _, a := range addrs {
		if i := Lookup(a); i.Version != 0 && !i.IsPrivate && !i.IsLoopback {
			return a, i
		}
	}
	return "", Info{}
}

// Lookup returns enrichment for an IP literal. host:port forms and
// surrounding whitespace are tolerated. Results are LRU-cached so
// repeated calls (e.g. listing the same sessions every poll) only
// pay the xdb cost once per distinct address.
func Lookup(raw string) Info {
	key := strings.TrimSpace(raw)
	if h, _, err := net.SplitHostPort(key); err == nil {
		key = h
	}
	// IPv6 literals can arrive bracketed (`[::1]`) — strip once we've
	// handled the host:port form above so a plain `[::1]` still works.
	key = strings.TrimPrefix(strings.TrimSuffix(key, "]"), "[")

	if v, ok := cache.get(key); ok {
		return v
	}

	info := Info{IP: key}
	ip := net.ParseIP(key)
	if ip == nil {
		cache.put(key, info)
		return info
	}
	if ip.To4() != nil {
		info.Version = 4
	} else {
		info.Version = 6
	}
	info.IsLoopback = ip.IsLoopback()
	info.IsPrivate = isPrivateOrReserved(ip)

	// Skip geo lookup for non-routable addresses regardless of version
	// — both the v4 and v6 datasets only carry public-internet ranges,
	// and a private IP would just return blanks anyway.
	if !info.IsPrivate && !info.IsLoopback {
		var region string
		var ok bool
		switch info.Version {
		case 4:
			region, ok = lookupV4(key)
		case 6:
			region, ok = lookupV6(key)
		}
		if ok {
			geo := parseRegion(region)
			geo.IP, geo.Version = info.IP, info.Version
			info = geo
		}
	}

	cache.put(key, info)
	return info
}

func lookupV4(ip string) (string, bool) { return v4.search(ip) }

func lookupV6(ip string) (string, bool) { return v6.search(ip) }

// parseRegion splits ip2region's pipe-delimited region string. Its layout
// changed over time, and a server may still hold an older file:
//
//	country|province|city|ISP|ISO code   now
//	country|province|city|ISP            before
//	country|area|province|city|ISP       until 2025; area is almost always 0
//
// A record tells its layout by itself: with a code at the end it is a
// current one, unless the area is empty and the province is not. No
// record of the pinned databases has a city without a province, which
// that would misread (0 of 58,911 distinct regions for IPv4 and 0 of
// 155,032 for IPv6).
//
// Missing values are "0" in the dataset and come back empty, as does the
// whole of a reserved range.
func parseRegion(region string) (info Info) {
	parts := strings.Split(region, "|")
	for i, v := range parts {
		if v = strings.TrimSpace(v); v == "0" || v == "Reserved" {
			v = ""
		}
		parts[i] = v
	}
	switch {
	case len(parts) == 5 && isCountryCode(parts[4]) && (parts[1] != "" || parts[2] == ""):
		info.CountryCode = parts[4]
	case len(parts) == 5:
		parts = append(parts[:1], parts[2:]...)
	case len(parts) != 4:
		return info
	}
	info.Country, info.Province, info.City, info.ISP = parts[0], parts[1], parts[2], parts[3]
	return info
}

func isCountryCode(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

// isPrivateOrReserved covers the ranges net.IP.IsPrivate misses that
// still aren't useful to look up: link-local, CGNAT (100.64/10),
// multicast, unspecified, plus IPv6 ULA (fc00::/7). IPv4-mapped v6
// addresses recurse into the v4 check so a tunneled RFC1918 still
// classifies as private.
func isPrivateOrReserved(ip net.IP) bool {
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		// CGNAT shared address space, RFC 6598.
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return true
		}
		return false
	}
	// IPv6 from here on. ULA fc00::/7 — IsPrivate already covers fd00::/8
	// (the locally-assigned half) but not the fc00::/8 reserved half;
	// treat both as non-routable.
	if len(ip) == net.IPv6len && (ip[0]&0xfe) == 0xfc {
		return true
	}
	return false
}

// --- bounded LRU ----------------------------------------------------

type lruCache struct {
	mu    sync.Mutex
	cap   int
	ll    *list.List
	index map[string]*list.Element
}

type lruEntry struct {
	key string
	val Info
}

func newLRU(capacity int) *lruCache {
	return &lruCache{
		cap:   capacity,
		ll:    list.New(),
		index: make(map[string]*list.Element, capacity),
	}
}

func (c *lruCache) get(key string) (Info, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.index[key]; ok {
		c.ll.MoveToFront(e)
		return e.Value.(*lruEntry).val, true
	}
	return Info{}, false
}

func (c *lruCache) put(key string, val Info) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.index[key]; ok {
		e.Value.(*lruEntry).val = val
		c.ll.MoveToFront(e)
		return
	}
	e := c.ll.PushFront(&lruEntry{key: key, val: val})
	c.index[key] = e
	if c.ll.Len() > c.cap {
		old := c.ll.Back()
		if old != nil {
			c.ll.Remove(old)
			delete(c.index, old.Value.(*lruEntry).key)
		}
	}
}

func (c *lruCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	c.index = make(map[string]*list.Element, c.cap)
}
