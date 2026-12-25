package plugin

import (
	"io/fs"
	"os"
	"path/filepath"
)

// fsTarget is what a path leads to. What is opened is checked by its final path.
type fsTarget struct{ path string }

func targetOf(path string) (*fsTarget, error) {
	resolved, err := filepath.EvalSymlinks(path)
	return &fsTarget{path: resolved}, err
}

func (t *fsTarget) close()    {}
func (t *fsTarget) anyOwner() {}

func (t *fsTarget) open(allow allowFunc) (*os.File, error)     { return openFileChecked(t.path, allow) }
func (t *fsTarget) openDir(allow allowFunc) (*fsDir, error)    { return openDirChecked(t.path, allow) }
func (t *fsTarget) lstat(allow allowFunc) (fs.FileInfo, error) { return lstatChecked(t.path, allow) }
