package backup

import (
	"context"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

func init() { WorkFactor = 1 }

// SetFree has every disk say that it has so much free, until the test ends.
func SetFree(t interface{ Cleanup(func()) }, bytes uint64) {
	before := freeOn
	t.Cleanup(func() { freeOn = before })
	freeOn = func(string) (uint64, error) { return bytes, nil }
}

// SetDatabaseTime replaces how long the database of a backup may take, and
// returns what it was.
func SetDatabaseTime(d time.Duration) time.Duration {
	defer func() { databaseTime = d }()
	return databaseTime
}

// Unpack unpacks a backup into dir as a restore does.
func Unpack(r io.Reader, password func() (string, error), dir string, withKEK bool) error {
	b, err := newReader(r, password)
	if err != nil {
		return err
	}
	b.withKEK = withKEK
	return b.unpack(dir)
}

// SetCreate replaces what makes the backup.
func (j *Jobs) SetCreate(f func(context.Context, *config.Options, CreateOptions, io.Writer) (*Manifest, error)) {
	j.create = f
}

// SetNow replaces the clock.
func (j *Jobs) SetNow(f func() time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.now = f
}

// WaitChecked waits until the whole file is checked.
func (in *Incoming) WaitChecked() {
	in.mu.Lock()
	u := in.cur
	in.mu.Unlock()
	u.busy.Wait()
}

// UnpackInto is Unpack that may write only room bytes.
func UnpackInto(r io.Reader, password func() (string, error), dir string, room int64) error {
	b, err := newReader(r, password)
	if err != nil {
		return err
	}
	b.room = room
	return b.unpack(dir)
}
