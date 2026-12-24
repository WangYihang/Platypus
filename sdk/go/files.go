package platypus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"time"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// maxReadFile is the most that ReadFile keeps in memory.
const maxReadFile = 16 << 20

// ErrTooLarge: the file is not one for ReadFile. Use Download.
var ErrTooLarge = errors.New("larger than 16 MiB")

// File is an entry of a directory.
type File struct {
	Name string
	Size int64
	// Mode has the type too, as Mode.IsDir. Its permissions are 0 if the host
	// has none, as on Windows.
	Mode    fs.FileMode
	ModTime time.Time
	// LinkTo is where a symbolic link leads.
	LinkTo string
}

// Files are the entries of a directory. After an error there is no more.
func (h *Host) Files(ctx context.Context, dir string) iter.Seq2[*File, error] {
	rows := list(ctx, h.client, func(project, cursor string) (*api.ListDirResponseJSON, error) {
		page, err := h.client.api.FSList(ctx, project, h.AgentID, dir, &api.FSListQuery{Limit: pageSize, Cursor: cursor})
		if err == nil && !page.Complete && page.NextCursor == "" {
			return nil, fmt.Errorf("%s: the agent is too old to list all of %s", h.Name, dir)
		}
		return page, err
	}, func(p *api.ListDirResponseJSON) []api.RestFileEntry { return p.Entries })
	return convert(rows, newFile)
}

func newFile(e *api.RestFileEntry) *File {
	return &File{
		Name: e.Name, Size: e.Size, Mode: fileMode(e.Mode), LinkTo: e.SymlinkTarget,
		ModTime: time.Unix(0, e.MtimeUnixNano),
	}
}

// fileMode is the st_mode of Unix as Go has it.
func fileMode(st int64) fs.FileMode {
	mode := fs.FileMode(st & 0o777) //nolint:gosec // G115: nine bits
	switch st & 0o170000 {
	case 0o040000:
		mode |= fs.ModeDir
	case 0o120000:
		mode |= fs.ModeSymlink
	case 0o010000:
		mode |= fs.ModeNamedPipe
	case 0o140000:
		mode |= fs.ModeSocket
	case 0o020000:
		mode |= fs.ModeDevice | fs.ModeCharDevice
	case 0o060000:
		mode |= fs.ModeDevice
	}
	for bit, special := range map[int64]fs.FileMode{0o4000: fs.ModeSetuid, 0o2000: fs.ModeSetgid, 0o1000: fs.ModeSticky} {
		if st&bit != 0 {
			mode |= special
		}
	}
	return mode
}

// ReadFile is the contents of a file on the host of at most 16 MiB.
func (h *Host) ReadFile(ctx context.Context, path string) ([]byte, error) {
	project, err := h.client.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	res, err := h.client.api.FSDownload(ctx, project, h.AgentID, path, &api.FSDownloadQuery{Length: maxReadFile + 1})
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(data) > maxReadFile {
		return nil, fmt.Errorf("%s: %w", path, ErrTooLarge)
	}
	return data, nil
}
