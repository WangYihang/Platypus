package storage

import (
	"net/url"
	"strings"
)

// sqliteFile is the file on disk of the database that rawURL (as for
// OpenURL) names, or "" for PostgreSQL and a database in memory.
func sqliteFile(rawURL string) string {
	if _, isSQLite := dialectForURL(rawURL); !isSQLite {
		return ""
	}
	path := sqlitePathFromURL(rawURL)
	if path == ":memory:" {
		return ""
	}
	uri, isURI := strings.CutPrefix(path, "file:")
	if !isURI {
		return path
	}
	name, query, _ := strings.Cut(uri, "?")
	if strings.Contains(query, "mode=memory") || strings.HasPrefix(name, ":memory:") {
		return ""
	}
	if rest, ok := strings.CutPrefix(name, "//"); ok { // file://[localhost]/path
		name = rest[max(strings.IndexByte(rest, '/'), 0):]
	}
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	return name
}
