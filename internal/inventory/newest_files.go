package inventory

// Backups (#585): what sys-files-read 1.2.0 answers to newest_files. The
// request is {"checks": [{"path": "/backup/db/*.sql.gz"}], "cursor": "",
// "max_bytes": 0}.

// NewestFilesPage has one item for each check, in their order.
type NewestFilesPage struct {
	Items      []NewestFiles `json:"items"`
	NextCursor string        `json:"next_cursor"`
	Done       bool          `json:"done"`
}

// How a check went. Only NewestOK says that all was read; it may still have
// found no file.
const (
	NewestOK         = "ok"
	NewestMissing    = "missing"    // the directory is not there
	NewestUnreadable = "unreadable" // there may be newer files than those found
	NewestTooMany    = "too_many"   // over a limit: not checked, not good
	NewestInvalid    = "invalid"    // not an absolute path
)

// NewestFiles is what one check found.
type NewestFiles struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// IsDir: only directories match, which are judged by age alone.
	IsDir bool `json:"is_dir"`
	// Matched counts the files, or with IsDir the directories. Files are the
	// newest six of them, the newest first.
	Matched int          `json:"matched"`
	Files   []NewestFile `json:"files"`
	// Links that a * met, which are left out.
	Links int `json:"links"`
}

// NewestFile is a file that matches. Size is 0 for a directory.
type NewestFile struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	MtimeUnix int64  `json:"mtime_unix"`
}
