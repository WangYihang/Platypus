package cli

import (
	"fmt"
	"io"
	"time"
)

const progressEvery = 200 * time.Millisecond

// progress is a line that says how far a copy is. It goes away at the end.
type progress struct {
	out   io.Writer
	name  string
	off   bool
	shown time.Time
}

func (p *progress) show(done, total int64) {
	if p.off || time.Since(p.shown) < progressEvery {
		return
	}
	p.shown = time.Now()
	how := bytesText(done)
	if total > 0 {
		how = fmt.Sprintf("%s of %s (%d%%)", bytesText(done), bytesText(total), done*100/total)
	}
	_, _ = fmt.Fprintf(p.out, "\r\x1b[K%s  %s", printable(p.name), how)
}

func (p *progress) end() {
	if !p.shown.IsZero() {
		_, _ = fmt.Fprint(p.out, "\r\x1b[K")
	}
}

// reader shows how much was read of r.
func (p *progress) reader(r io.Reader) io.Reader { return &counted{Reader: r, p: p} }

type counted struct {
	io.Reader
	p *progress
	n int64
}

func (c *counted) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.n += int64(n)
	c.p.show(c.n, 0)
	return n, err
}

func bytesText(n int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	v, i := float64(n), 0
	for ; v >= 1024 && i < len(units)-1; i++ {
		v /= 1024
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
