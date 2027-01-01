package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
)

// compareArchives names a file in which two packages differ, or returns "". Both
// are a wheel (zip) or a .tar.gz; times and owners do not count.
func compareArchives(a, b []byte) (string, error) {
	first, err := contents(a)
	if err != nil {
		return "", err
	}
	second, err := contents(b)
	if err != nil {
		return "", err
	}
	for name, sum := range first {
		other, ok := second[name]
		if !ok {
			return name + " is only in ours", nil
		}
		if sum != other {
			return name + " differs", nil
		}
	}
	for name := range second {
		if _, ok := first[name]; !ok {
			return name + " is only in the public one", nil
		}
	}
	return "", nil
}

// contents has for each file what is in it: a hash, or where a link leads.
func contents(data []byte) (map[string]string, error) {
	if bytes.HasPrefix(data, []byte("PK")) {
		return zipContents(data)
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for t := tar.NewReader(io.LimitReader(z, maxAnswer)); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		sum, err := hash(t)
		if err != nil {
			return nil, err
		}
		if err := add(files, h.Name, fmt.Sprintf("%c %v %s %s", h.Typeflag, h.Mode&0o111 != 0, h.Linkname, sum)); err != nil {
			return nil, err
		}
	}
}

func zipContents(data []byte) (map[string]string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		body, err := f.Open()
		if err != nil {
			return nil, err
		}
		sum, err := hash(body)
		_ = body.Close()
		if err != nil {
			return nil, err
		}
		if err := add(files, f.Name, fmt.Sprintf("%v %s", f.Mode()&0o111 != 0, sum)); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// add refuses a name that is there twice: which of them counts depends on who unpacks it.
func add(files map[string]string, name, content string) error {
	if _, twice := files[name]; twice {
		return fmt.Errorf("%s is in it twice", name)
	}
	files[name] = content
	return nil
}

func hash(r io.Reader) (string, error) {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(r, maxAnswer+1))
	if err == nil && n > maxAnswer {
		err = errors.New("too large")
	}
	return fmt.Sprintf("%x", h.Sum(nil)), err
}
