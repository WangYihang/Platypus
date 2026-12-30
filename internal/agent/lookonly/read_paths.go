package lookonly

// Look-only readable-path table (#710, H1.4).
//
// Pinning the signer of a reserved plugin id (H1.1–H1.3) stops a hostile
// server from installing its own program under a shipped reader's name. It does
// not stop a genuine, system-signed reader whose manifest fs.read is wide from
// being driven, under look-only, to read more than its one allowed job needs.
// The manifest is the server's declaration; a future system-signed manifest
// could widen it. So the agent keeps its OWN bound, here, independent of the
// manifest: for every look-only-allowed method that touches the filesystem, a
// fixed list of the paths it may read, split by what the host function does —
// looking (listdir, stat, readlink) versus reading content (read, readRange).
//
// The rule is fail-closed: a method with no row reads nothing through the fs
// host functions while the host is look-only. coverage_test.go checks that
// every allowed method is either in this table or in noFSMethods (the
// command- and network-based readers, which never touch the fs host
// functions), so a reader added to allowedPluginMethods later cannot slip
// through unclassified.
//
// The lists are hardcoded, seeded from the readers' manifests as they ship
// today and then hardened (broad /proc entries named down to the files a
// reader actually reads, /proc/<pid>/{environ,mem,fd,cwd,root} never listed,
// credential-file content refused, SSH private-key content refused). They are
// a SUBSET of each reader's manifest fs.read: under look-only a reader may read
// less than it may normally, never more. The enforcement, the symlink/TOCTOU
// handling and the /proc denylist that backs this up live in the agent's
// plugin package (look_only_read.go); this file is only the data and its
// lookups, kept next to allowedPluginMethods so the two stay in step.

// ReadClass is which kind of fs host function is in flight.
type ReadClass int

const (
	// ReadLook is listdir, stat or readlink: metadata only.
	ReadLook ReadClass = iota
	// ReadContent is read or readRange: the bytes of a file.
	ReadContent
)

// readRule is what one (plugin, method) may read under look-only.
type readRule struct {
	// look lists the globs allowed for listdir/stat/readlink. When anyLook is
	// true it is ignored and any path may be looked at (the general metadata
	// browser, sys-files-read).
	look []string
	// content lists the globs allowed for read/readRange. Empty means no
	// content may be read at all (metadata-only readers).
	content []string
	anyLook bool
}

// both allows the same paths for looking and for content: the common reader
// that reads the files it is pointed at.
func both(paths ...string) readRule { return readRule{look: paths, content: paths} }

// lookMeta allows looking at the paths but refuses all content (credential
// files: where, not what).
func lookMeta(paths ...string) readRule { return readRule{look: paths} }

// split allows a wide set for looking and a narrower set for content (SSH:
// private keys may be seen but not read; a broad audit may stat widely but
// read only a few configs).
func split(look, content []string) readRule { return readRule{look: look, content: content} }

// ReadRule returns the look and content globs a (plugin, method) may read under
// look-only, whether looking is unrestricted, and whether a row exists at all.
// With no row the agent refuses every fs host function for that method.
func ReadRule(pluginID, method string) (look, content []string, anyLook, hasRow bool) {
	if byMethod, ok := lookOnlyReadPaths[pluginID]; ok {
		if r, ok := byMethod[method]; ok {
			return r.look, r.content, r.anyLook, true
		}
	}
	return nil, nil, false, false
}

// TouchesNoFS reports whether a look-only-allowed (plugin, method) is a
// command- or network-based reader that never calls the fs host functions, and
// so needs no read-path row. coverage_test.go keeps this list honest.
func TouchesNoFS(pluginID, method string) bool {
	return noFSMethods[pluginID][method]
}
