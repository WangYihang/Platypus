package agent

import (
	"math"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestFileSystemUsage(t *testing.T) {
	read := FileSystemUsage()
	for range 2 { // a second reading is let in
		got := read(t.Context())
		if len(got) == 0 || len(got) > maxFileSystems {
			t.Fatalf("%d file systems", len(got))
		}
		for _, d := range got {
			if d.GetMountpoint() == "" || d.GetUsedPercent() < 0 || d.GetUsedPercent() > 100 {
				t.Errorf("file system %v", d)
			}
		}
	}
}

// The pages of a host show the percentage that its alerts go by.
func TestDisksAreAsFullAsForTheAlerts(t *testing.T) {
	shown := map[string]float32{}
	var info v2pb.SysInfoResponse
	collectDisks(t.Context(), &info)
	for _, d := range info.Disks {
		shown[d.GetMountpoint()] = d.GetUsedPercent()
	}
	for _, d := range fileSystemUsage(t.Context()) {
		if got, ok := shown[d.GetMountpoint()]; !ok || math.Abs(float64(got-d.GetUsedPercent())) > 1 {
			t.Errorf("%s is %v%% full, %v%% for the alerts", d.GetMountpoint(), got, d.GetUsedPercent())
		}
	}
}

func TestIsRemoteFS(t *testing.T) {
	for fs, want := range map[string]bool{"ext4": false, "NTFS": false, "fuseblk": false, "nfs4": true, "fuse.sshfs": true, "CIFS": true} {
		if IsRemoteFS(fs) != want {
			t.Errorf("IsRemoteFS(%q) = %v", fs, !want)
		}
	}
}

func BenchmarkFileSystemUsage(b *testing.B) {
	for b.Loop() {
		fileSystemUsage(b.Context())
	}
}

func TestIsPseudoFS(t *testing.T) {
	for _, fs := range []string{"tmpfs", "devfs", "ptyfs", "fdescfs"} {
		if !IsPseudoFS(fs) {
			t.Errorf("%s is shown as a disk", fs)
		}
	}
	for _, fs := range []string{"ext4", "ffs", "ufs", "zfs", "apfs", "overlay"} {
		if IsPseudoFS(fs) {
			t.Errorf("%s is not shown", fs)
		}
	}
}
