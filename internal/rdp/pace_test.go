package rdp

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/rfb"
)

// A desktop that fills many pixels with a few bytes is slowed, not ended.
func TestPace(t *testing.T) {
	black := append(le16(0, 0, 255, 255, 256, 256, 16, bitmapRuns|bitmapNoHead, 3), 0xf0, 0, 0xff)
	const pixels = 256 * 256
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		u := updates{screen: &screen{to: &watcher{t: t}}, pace: newPace(ctx)}
		must(t, u.screen.resize(rfb.Screen{Width: 256, Height: 256}))
		paint := func(n int) error {
			return u.update(updateBitmap, append(le16(updateBitmap, n), bytes.Repeat(black, n)...))
		}
		begin := time.Now()
		must(t, paint(workEachSecond/(pixels+leastWork)))
		same(t, time.Duration(0), time.Since(begin), "the first second")
		must(t, paint(workEachSecond/(pixels+leastWork)))
		same(t, time.Second, time.Since(begin).Round(10*time.Millisecond), "the next")
		cancel()
		if err := paint(1); !errors.Is(err, context.Canceled) {
			t.Error("goes on after the session:", err)
		}
	})
}
