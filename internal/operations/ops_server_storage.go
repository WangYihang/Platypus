package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/datadisk"
)

// ServerStorage is the disks of the server and what takes the space.
type ServerStorage struct {
	Disks []ServerDisk `json:"disks"`
	// Parts are what is in the data directory, the largest first.
	Parts []StoragePart `json:"parts"`
}

// ServerDisk is a disk that the server writes to.
type ServerDisk struct {
	// Path is a directory of the server on it.
	Path       string   `json:"path"`
	Holds      []string `json:"holds" enums:"data,database,recordings"`
	FreeBytes  uint64   `json:"free_bytes"`
	TotalBytes uint64   `json:"total_bytes"`
	// WarnBelowBytes is the free space below which level is low.
	WarnBelowBytes uint64 `json:"warn_below_bytes"`
	// Level is empty while there is enough room.
	Level string `json:"level" enums:",low,critical"`
}

// StoragePart is some of the content of the data directory.
type StoragePart struct {
	// Name: files are those of bulk tasks, agents the downloads for hosts.
	Name  string `json:"name" enums:"database,recordings,backups,agents,plugins,files,other"`
	Bytes int64  `json:"bytes"`
}

func (s *Service) getServerStorage(_ context.Context, _ *Call, _ *SettingsRequest) (*ServerStorage, error) {
	if s.disks == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "the server does not know its disks")
	}
	out := &ServerStorage{Disks: []ServerDisk{}, Parts: []StoragePart{}}
	for _, d := range s.disks.Now() {
		out.Disks = append(out.Disks, serverDisk(d))
	}
	for _, p := range s.disks.Parts() {
		out.Parts = append(out.Parts, StoragePart(p))
	}
	return out, nil
}

func serverDisk(d datadisk.Disk) ServerDisk {
	return ServerDisk{Path: d.Path, Holds: d.Holds, FreeBytes: d.Free, TotalBytes: d.Total, WarnBelowBytes: d.WarnBelow, Level: string(d.Level)}
}
