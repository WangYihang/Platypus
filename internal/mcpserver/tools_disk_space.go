package mcpserver

import (
	"fmt"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

// diskSpaceView is operations.HostDiskSpace with one level of the tree.
type diskSpaceView struct {
	HostID      string                       `json:"host_id"`
	FileSystems []operations.FileSystemSpace `json:"file_systems,omitempty" jsonschema:"The file systems of the host, or those searched before while unavailable is set."`
	Unavailable *apierror.Body               `json:"unavailable,omitempty" jsonschema:"Why the host cannot be searched now: it is offline, its agent is too old, or its system is not Linux."`
	Result      *diskSpaceLevel              `json:"result,omitempty" jsonschema:"With mountpoint: what its last search found."`
}

type diskSpaceLevel struct {
	operations.DiskSpaceReport
	Directory operations.DiskSpaceEntry   `json:"directory" jsonschema:"The mount point, or the directory at path. others counts its entries that are not listed."`
	Entries   []operations.DiskSpaceEntry `json:"entries" jsonschema:"Its 20 largest entries, the largest first."`
}

func viewDiskSpace(_ *operations.HostDiskSpaceRequest, r *operations.HostDiskSpace) *diskSpaceView {
	out := &diskSpaceView{HostID: r.HostID, FileSystems: r.FileSystems, Unavailable: r.Unavailable}
	if r.Result == nil {
		return out
	}
	out.Result = &diskSpaceLevel{DiskSpaceReport: r.Result.DiskSpaceReport, Directory: r.Result.Tree.DiskSpaceEntry, Entries: []operations.DiskSpaceEntry{}}
	for _, e := range r.Result.Tree.Entries {
		out.Result.Entries = append(out.Result.Entries, e.DiskSpaceEntry)
	}
	return out
}

// diskSpaceTools shows what uses the space of a file system (#582).
func diskSpaceTools(ops *operations.Service) []Tool {
	return []Tool{toolMapped(ops.GetHostDiskSpace,
		"Show what uses the space of a host's file systems. Without mountpoint: the file systems and when each was last searched. "+
			"With mountpoint: the result of its last search: the largest directories and files, deleted files that a process still has open, places known to grow, and the directories with the most entries. "+
			"entries is one level: pass path for the entries of a directory in it. This tool never starts a search, so say so when there is none or it is old."+untrusted,
		viewDiskSpace,
		func(_ *operations.HostDiskSpaceRequest, r *diskSpaceView) string {
			if r.Result == nil {
				text := fmt.Sprintf("%d file systems of %s", len(r.FileSystems), r.HostID)
				if r.Unavailable != nil {
					text += "; the host could not be asked: " + r.Unavailable.Error
				}
				return text
			}
			fs := r.Result.FileSystem
			text := fmt.Sprintf("%s of %s: %d of %d bytes used, %d bytes in %s", fs.Mountpoint, r.HostID,
				fs.UsedBytes, fs.TotalBytes, r.Result.Directory.Bytes, r.Result.Directory.Name)
			if r.Result.StoppedAfter != "" {
				text += "; the search stopped early, sizes are at least this"
			}
			return text
		})}
}
