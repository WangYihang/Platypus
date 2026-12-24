package backup

import "io"

func init() { workFactor = 1 }

// Unpack unpacks a backup into dir as a restore does.
func Unpack(r io.Reader, password func() (string, error), dir string, withKEK bool) error {
	b, err := newReader(r, password)
	if err != nil {
		return err
	}
	b.withKEK = withKEK
	return b.unpack(dir)
}
