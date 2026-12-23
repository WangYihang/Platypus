package agent

import "testing"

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

func TestIsRemoteFS(t *testing.T) {
	for fs, want := range map[string]bool{"ext4": false, "NTFS": false, "fuseblk": false, "nfs4": true, "fuse.sshfs": true, "CIFS": true} {
		if isRemoteFS(fs) != want {
			t.Errorf("isRemoteFS(%q) = %v", fs, !want)
		}
	}
}

func BenchmarkFileSystemUsage(b *testing.B) {
	for b.Loop() {
		fileSystemUsage(b.Context())
	}
}

func TestSkipFsType(t *testing.T) {
	for _, fs := range []string{"tmpfs", "devfs", "ptyfs", "fdescfs"} {
		if !skipFsType(fs) {
			t.Errorf("%s is shown as a disk", fs)
		}
	}
	for _, fs := range []string{"ext4", "ffs", "ufs", "zfs", "apfs", "overlay"} {
		if skipFsType(fs) {
			t.Errorf("%s is not shown", fs)
		}
	}
}
