package desktoprec

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Repair ends the recording in dir that a crash cut off, whose earlier parts may
// be elsewhere already: it takes the last block out if it is not whole, and
// writes the index. It does nothing to a recording that has its end.
func Repair(dir string) (st Stats, repaired bool, err error) {
	index, err := os.OpenFile(filepath.Join(dir, indexName), os.O_RDWR, 0) //nolint:gosec // G304: in the spool
	if errors.Is(err, os.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	defer func() { err = errors.Join(err, index.Close()) }()
	names, err := filepath.Glob(filepath.Join(dir, "*"+PicturesEnding))
	if err != nil {
		return st, false, err
	}
	if len(names) == 0 { // it had just begun
		return st, false, os.Remove(index.Name())
	}
	slices.Sort(names)
	for i, name := range names {
		if st, err = repairPart(name, index, i == len(names)-1); err != nil {
			return st, false, err
		}
	}
	return st, true, os.Remove(index.Name())
}

// repairPart takes out what is behind the last whole block. The last part gets the
// index, and the stats are those of all.
func repairPart(name string, index *os.File, last bool) (st Stats, err error) {
	n, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(name), PicturesEnding))
	if err != nil {
		return st, err
	}
	f, err := os.OpenFile(name, os.O_RDWR, 0) //nolint:gosec // G304: in the spool
	if err != nil {
		return st, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	line, count, before, err := blocksBefore(index, n)
	if err != nil {
		return st, err
	}
	p := &parts{f: f}
	if n == 1 {
		p.end = int64(line)
	}
	st.Blocks = count
	for {
		h, ok := blockAt(f, p.end)
		if !ok {
			break
		}
		if _, err := index.WriteAt(h.append(nil, indexMark), (st.Blocks+1)*headSize); err != nil {
			return st, err
		}
		p.end += headSize + int64(h.packedLength)
		st.Blocks++
		st.Ms = int64(h.last)
	}
	if err := f.Truncate(p.end); err != nil {
		return st, err
	}
	if last {
		err = appendIndex(p, index, line, st.Blocks)
	}
	st.Bytes = before + p.end
	return st, err
}

// blocksBefore reads from the index how many blocks the parts before part have,
// and how large these are together.
func blocksBefore(index io.ReaderAt, part int) (line int, count, size int64, err error) {
	p := make([]byte, headSize)
	if _, err := index.ReadAt(p, 0); err != nil {
		return 0, 0, 0, err
	}
	line = int(parseHead(p).packedLength)
	if part == 1 {
		return line, 0, 0, nil
	}
	size = int64(line)
	for begun := 0; ; count++ {
		if _, err := index.ReadAt(p, (count+1)*headSize); errors.Is(err, io.EOF) {
			return line, count, size, nil
		} else if err != nil {
			return 0, 0, 0, err
		}
		h := parseHead(p)
		if h.kind&kindPart != 0 {
			if begun++; begun == part {
				return line, count, size, nil
			}
		}
		size += headSize + int64(h.packedLength)
	}
}

// blockAt reads the head of a block that is there as a whole.
func blockAt(f *os.File, at int64) (h head, ok bool) {
	st, err := f.Stat()
	if err != nil {
		return h, false
	}
	p := make([]byte, headSize)
	if _, err := f.ReadAt(p, at); err != nil || p[0] != blockMark {
		return h, false
	}
	h = parseHead(p)
	return h, at+headSize+int64(h.packedLength) <= st.Size()
}
