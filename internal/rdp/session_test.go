package rdp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/rfb"
)

func le16(n ...int) (out []byte) {
	for _, v := range n {
		out = binary.LittleEndian.AppendUint16(out, uint16(v))
	}
	return out
}

func le32(n int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(n)) }

func tpkt(parts ...[]byte) []byte {
	p := slices.Concat(parts...)
	return append(binary.BigEndian.AppendUint16([]byte{3, 0}, uint16(4+len(p))), p...)
}

// onChannel is a message of MCS on the main channel.
func onChannel(kind byte, p []byte) []byte {
	n := binary.BigEndian.AppendUint16(nil, uint16(len(p))|0x8000)
	return tpkt(dataHead, []byte{kind, 0, 6, 0x03, 0xeb, 0x70}, n, p)
}

func controlled(kind int, p ...[]byte) []byte {
	body := slices.Concat(p...)
	return slices.Concat(le16(controlHeadSize+len(body), controlVersion|kind, 1002), body)
}

func shared(kind, packed byte, p []byte) []byte {
	return controlled(controlData, make([]byte, 8), []byte{kind, packed, 0, 0}, p)
}

func utf16le(s string) (out []byte) {
	for _, r := range s {
		out = append(out, le16(int(r))...)
	}
	return out
}

// connectMessage asks for a size and channels.
func connectMessage(width, height, channels int, more ...byte) []byte {
	core := slices.Concat(le16(blockCore, 56), le32(0x80004), le16(width, height), make([]byte, 12), utf16le("the computer 15"), le16(0))
	blocks := slices.Concat(core, le16(blockChannels, 8+12*channels), le32(channels), make([]byte, 12*channels), more)
	return tpkt(dataHead, []byte{mcsConnect, 0x65}, []byte("..Duca"), []byte{byte(len(blocks))}, blocks)
}

func demandMessage(width, height int) []byte {
	set := slices.Concat(le16(capabilityBitmap, 24), make([]byte, 8), le16(width, height), make([]byte, 8))
	return onChannel(mcsFromDesktop, controlled(controlDemand, le32(7), le16(4, 4+len(set)), []byte("RDP\x00"), le16(1, 0), set))
}

func infoMessage(password, program int) []byte {
	return onChannel(mcsFromBrowser, slices.Concat(le32(signInInfo), make([]byte, 12), le16(password, program, 0)))
}

var confirmMessage = onChannel(mcsFromBrowser, controlled(controlConfirm))

func negotiationMessage(what, kind, flags byte, protocols int) []byte {
	return tpkt([]byte{14, what, 0, 0, 0, 0, 0}, []byte{kind, flags, 8, 0}, le32(protocols))
}

func der(t testing.TB, v any) []byte {
	raw, err := asn1.Marshal(v)
	must(t, err)
	return raw
}

var testCertificate = sync.OnceValue(func() tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	raw, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}
})

// windows is what a desktop answers in the tests.
type windows struct {
	negotiated []byte
	failure    int64 // of the password
	hangUp     bool  // instead of an answer to it
	last       int
	after      func(io.ReadWriter) // the sign-in
}

func (w windows) serve(t testing.TB, conn net.Conn) {
	defer func() { _ = conn.Close() }()
	if _, err := readTPKT(conn, "test"); err != nil {
		return
	}
	if _, err := conn.Write(w.negotiated); err != nil {
		return
	}
	inside := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{testCertificate()}})
	answer := signInMessage{Version: 6, Key: []byte("key")}
	for i := range 3 {
		m, _, err := readSignIn(inside, "test")
		if err != nil || len(m.Password) > 0 {
			break
		}
		if i == 1 && w.hangUp {
			return
		}
		if i == 1 {
			answer.Error = w.failure
		}
		if _, err := inside.Write(der(t, answer)); err != nil {
			return
		}
	}
	if _, err := inside.Write(le32(w.last)); err != nil || w.after == nil {
		return
	}
	w.after(inside)
}

// signIn plays the browser, up to its first message after the sign-in.
func signIn(t testing.TB, browser io.ReadWriter, x224, connect []byte) {
	send := func(p []byte) bool { _, err := browser.Write(p); return err == nil }
	if !send(der(t, cleanPath{Version: cleanPathVersion, Destination: "elsewhere:22", X224: x224})) {
		return
	}
	if _, err := readDER(browser, "test"); err != nil {
		return
	}
	for range 2 {
		if !send(der(t, signInMessage{Version: 6, Key: []byte("key")})) {
			return
		}
		if _, _, err := readSignIn(browser, "test"); err != nil {
			return
		}
	}
	if !send(der(t, signInMessage{Version: 6, Password: []byte("encrypted")})) {
		return
	}
	if _, err := io.ReadFull(browser, make([]byte, 4)); err != nil {
		return
	}
	send(connect)
}

var (
	goodRequest = negotiationMessage(x224Request, negRequest, 0, protocolNLA|protocolNLA2|1)
	goodAnswer  = negotiationMessage(x224Confirm, negResponse, 0, protocolNLA2)
)

func accept(context.Context, *x509.Certificate) error { return nil }

func TestSignInRefused(t *testing.T) {
	other := errors.New("another certificate")
	for name, c := range map[string]struct {
		windows windows
		request []byte
		connect []byte
		check   func(context.Context, *x509.Certificate) error
		want    string
	}{
		"wrong password":        {windows: windows{failure: 0xc000006d}, want: RefusedWrong},
		"the same, negative":    {windows: windows{failure: -0x3fffff93}, want: RefusedWrong},
		"locked":                {windows: windows{failure: 0xc0000234}, want: RefusedLocked},
		"must be changed":       {windows: windows{failure: 0xc0000224}, want: RefusedChange},
		"another reason":        {windows: windows{failure: 0xc0001234}, want: "0xc0001234"},
		"no reason":             {windows: windows{hangUp: true}, want: RefusedWrong},
		"no right to sign in":   {windows: windows{last: 5}, want: RefusedNotAllowed},
		"no NLA":                {windows: windows{negotiated: negotiationMessage(x224Confirm, negResponse, 0, 1)}, want: "Network Level Authentication"},
		"a failure":             {windows: windows{negotiated: negotiationMessage(x224Confirm, 3, 0, 2)}, want: "Network Level Authentication"},
		"a browser without NLA": {request: negotiationMessage(x224Request, negRequest, 0, 1), want: "Network Level Authentication"},
		"another way":           {request: negotiationMessage(x224Request, negRequest, 1, 3), want: "Network Level Authentication"},
		"another certificate":   {check: func(context.Context, *x509.Certificate) error { return other }, want: other.Error()},
		"a channel":             {connect: connectMessage(800, 600, 1), want: "more than the picture"},
		"a block":               {connect: connectMessage(800, 600, 0, 0x0a, 0xc0, 4, 0), want: "not supported (0xc00a)"},
		"no size":               {connect: connectMessage(0, 0, 0), want: "size"},
		"no first message":      {connect: tpkt(dataHead), want: "cannot be read"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.windows.negotiated == nil {
				c.windows.negotiated = goodAnswer
			}
			if c.request == nil {
				c.request = goodRequest
			}
			if c.connect == nil {
				c.connect = connectMessage(800, 600, 0)
			}
			if c.check == nil {
				c.check = accept
			}
			_, _, err := start(t, c.windows, c.request, c.connect, c.check)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want %q, got %v", c.want, err)
			}
		})
	}
}

// start opens a desktop up to the end of the sign-in.
func start(t testing.TB, w windows, x224, connect []byte, check func(context.Context, *x509.Certificate) error) (*Session, net.Conn, error) {
	near, desktop := net.Pipe()
	browser, page := net.Pipe()
	t.Cleanup(func() { _ = errors.Join(near.Close(), page.Close(), browser.Close()) })
	go w.serve(t, desktop)
	go signIn(t, page, x224, connect)
	s := NewSession(browser, near, "", check)
	size, err := s.Handshake()
	if err == nil {
		same(t, rfb.Screen{Width: 800, Height: 600}, size)
	}
	return s, page, err
}

// typist notes the input as lines.
type typist struct {
	*watcher
	mu    sync.Mutex
	lines []string
}

func (r *typist) add(format string, v ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, fmt.Sprintf(format, v...))
}

func (r *typist) Key(down bool, sym, scancode uint32, text string) {
	r.add("%v %x %x %q", down, sym, scancode, text)
}
func (r *typist) Pointer(x, y, buttons int) { r.add("%d,%d %d", x, y, buttons) }

// What either side sends arrives unchanged at the other one, and is recorded.
func TestSession(t *testing.T) {
	pictures := slices.Concat(demandMessage(windowsScreen.Width, windowsScreen.Height), windowsBytes(t))
	typed := slices.Concat(infoMessage(0, 0), confirmMessage,
		onChannel(mcsFromBrowser, shared(dataFonts, 0, make([]byte, 8))),
		[]byte{2 << 2, 6, 0, 0x1e, 1, 0x1e}, // a, down and up
	)
	var got []byte
	arrived := make(chan struct{})
	connect := connectMessage(800, 600, 0)
	s, page, err := start(t, windows{negotiated: goodAnswer, after: func(rw io.ReadWriter) {
		got = make([]byte, len(connect)+len(typed))
		_, _ = io.ReadFull(rw, got)
		close(arrived)
		_, _ = rw.Write(pictures)
	}}, goodRequest, connect, func(_ context.Context, c *x509.Certificate) error {
		same(t, true, bytes.Equal(testCertificate().Certificate[0], c.Raw))
		return nil
	})
	must(t, err)
	r := &typist{watcher: &watcher{t: t}}
	s.Record(r)
	ended := make(chan error, 1)
	go func() { ended <- s.Run() }()
	go func() { _, _ = page.Write(typed) }()
	seen := make([]byte, len(pictures))
	_, err = io.ReadFull(page, seen)
	must(t, err)
	<-arrived
	same(t, true, bytes.Equal(pictures, seen))
	same(t, true, bytes.Equal(slices.Concat(connect, typed), got))
	same(t, true, errors.Is(<-ended, io.EOF))
	same(t, windowsScreen, r.size)
	same(t, []string{`true 61 1e "a"`, `false 61 1e "a"`}, r.lines)
}

func TestInput(t *testing.T) {
	r := &typist{watcher: &watcher{t: t}}
	s := NewSession(nil, nil, "", nil)
	s.Record(r)
	fast := func(events int, p ...[]byte) error {
		body := slices.Concat(p...)
		f, err := readFrame(bufReader(append([]byte{byte(events << 2), byte(2 + len(body))}, body...)), browserSide)
		must(t, err)
		read, err := readInput(f)
		for _, e := range read {
			s.owner.do(e)
		}
		return err
	}
	must(t, fast(5, []byte{0, 0x2a, 0, 0x03, 0, 0x1e}, []byte{1, 0x2a, 0, 0x1e}))                              // Shift: @ A, then a
	must(t, fast(4, []byte{0, 0x3a, 0, 0x1e, 0, 0x02}, []byte{1, 0x3a}))                                       // CapsLock is for letters
	must(t, fast(4, []byte{2, 0x4b, 0, 0x4b, 3 << 5, 0, 0x4b}))                                                // left, 4, and without NumLock left again
	must(t, fast(3, []byte{4 << 5}, le16(0x4e2d), []byte{4 << 5}, le16(0xd83d), []byte{4 << 5}, le16(0xde00))) // 中 and 😀
	must(t, fast(2, []byte{4 << 5}, le16('é'), []byte{4, 0x1d}))
	must(t, fast(6, []byte{1 << 5}, le16(0x9000, 10, 20), []byte{1 << 5}, le16(0xa000, 11, 20), []byte{1 << 5}, le16(0x1000, 11, 20),
		[]byte{1 << 5}, le16(0x0388, 0, 0), []byte{2 << 5}, le16(0x8001, 12, 20), []byte{6 << 5}, le32(9)))
	must(t, fast(0, []byte{1, 1 << 5}, le16(0x0800, 13, 21)))
	same(t, []string{
		`true ffe1 2a ""`, `true 40 3 "@"`, `true 41 1e "A"`, `false ffe1 2a ""`, `true 61 1e "a"`,
		`true ffe5 3a ""`, `true 41 1e "A"`, `true 31 2 "1"`, `false ffe5 3a ""`,
		`true ff51 cb ""`, `true ffb4 4b "4"`, `true ff51 4b ""`,
		`true 1004e2d 0 "中"`, `true 100d83d 0 ""`, `true 101f600 0 "😀"`,
		`true e9 0 "é"`, `true ff13 1d ""`,
		"10,20 1", "11,20 5", "11,20 4", "11,20 20", "11,20 4", "12,20 132",
		"13,21 132",
	}, r.lines)
	for name, err := range map[string]error{
		"the wheel with a button": fast(1, []byte{1 << 5}, le16(0x9200, 1, 1)), "the wheel with a move": fast(1, []byte{1 << 5}, le16(0x0a00, 1, 1)),
		"a relative move": fast(1, []byte{5 << 5}, le16(0, 1, 1)), "more than it says": fast(1, []byte{0, 0x1e, 0}), "less": fast(2, []byte{0, 0x1e}),
	} {
		if err == nil {
			t.Errorf("%s passed", name)
		}
	}
}

// Whatever could reach the desktop as input without being recorded ends the
// session, and so does the password.
func TestBrowserMessages(t *testing.T) {
	keys := shared(0x1c, 0, make([]byte, 16)) // input on the slow path
	inParts := onChannel(mcsFromBrowser, keys)
	inParts[12] = 0x40
	elsewhere := onChannel(mcsFromBrowser, keys)
	elsewhere[11]++
	license := onChannel(mcsFromBrowser, slices.Concat(le16(signInLicense, 0), keys))
	try := func(msgs ...[]byte) error {
		var check browserCheck
		for r := bufReader(slices.Concat(msgs...)); ; {
			f, err := readFrame(r, browserSide)
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err == nil {
				err = check.message(f.body)
			}
			if err != nil {
				return err
			}
		}
	}
	must(t, try(infoMessage(0, 0), license, confirmMessage, onChannel(mcsFromBrowser, shared(dataRefresh, 0, nil))))
	for name, msgs := range map[string][][]byte{
		"the password":              {infoMessage(12, 0)},
		"a program":                 {infoMessage(0, 12)},
		"slow input":                {onChannel(mcsFromBrowser, keys)},
		"in parts":                  {inParts},
		"on another channel":        {elsewhere},
		"behind something else":     {onChannel(mcsFromBrowser, slices.Concat(shared(dataFonts, 0, nil), keys))},
		"as a license":              {confirmMessage, license},
		"to stop the pictures":      {onChannel(mcsFromBrowser, shared(0x23, 0, make([]byte, 4)))},
		"packed":                    {onChannel(mcsFromBrowser, shared(dataFonts, packPacked, nil))},
		"with flags of another use": {onChannel(mcsFromBrowser, slices.Concat(le16(signInLicense, 7), keys))},
		"another first message":     {connectMessage(1, 1, 0)},
		"without a head":            {tpkt([]byte{2, 0xf0, 0}, keys)},
	} {
		var bad *rfb.Error
		if err := try(msgs...); !errors.As(err, &bad) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A desktop that hangs up in the sign-in or says nothing does not keep it open.
func TestSilentDesktop(t *testing.T) {
	defer func(d time.Duration) { handshakeWait = d }(handshakeWait)
	handshakeWait = 20 * time.Millisecond
	near, desktop := net.Pipe()
	browser, page := net.Pipe()
	defer func() { _ = errors.Join(desktop.Close(), page.Close()) }()
	go signIn(t, page, goodRequest, nil)
	_, err := NewSession(browser, near, "", accept).Handshake()
	if err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Fatal(err)
	}
}

func bufReader(p []byte) *bufio.Reader { return bufio.NewReader(bytes.NewReader(p)) }

type endless struct {
	io.Reader
	io.Writer
}

func FuzzFromDesktop(f *testing.F) {
	f.Add(demandMessage(64, 64))
	f.Add(onChannel(mcsFromDesktop, shared(dataUpdate, 0, le16(updateBitmap, 0))))
	f.Add(windowsBytes(f)[:2000])
	f.Fuzz(func(t *testing.T, p []byte) {
		s := NewSession(endless{nil, io.Discard}, nil, "", nil)
		s.Record(&watcher{t: t})
		s.fromD = bufReader(slices.Concat(demandMessage(100, 70), p))
		if s.fromDesktop() == nil {
			t.Fatal("no end")
		}
		s.updates.screen.record()
	})
}

func FuzzFromBrowser(f *testing.F) {
	f.Add(slices.Concat(infoMessage(0, 0), confirmMessage, []byte{4, 4, 0, 0x1e}))
	f.Add(connectMessage(800, 600, 0))
	f.Fuzz(func(t *testing.T, p []byte) {
		s := NewSession(endless{bytes.NewReader(p), nil}, nil, "", nil)
		near, far := net.Pipe()
		s.inside = near
		go func() { _, _ = io.Copy(io.Discard, far) }()
		defer func() { _ = near.Close() }()
		s.Record(&typist{watcher: &watcher{t: t}})
		if s.fromBrowser() == nil {
			t.Fatal("no end")
		}
		if len(p) > 7 {
			_, _ = readConnect(p, "x")
			_, _, _ = negotiation(p, x224Request)
		}
		_, _, _ = readSignIn(bytes.NewReader(p), "test")
	})
}

// Input does not pass a browser that takes no pictures.
func TestInputWaitsForTheBrowser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		browser, page := net.Pipe()
		s := NewSession(browser, nil, "", nil)
		s.Record(&typist{watcher: &watcher{t: t}})
		s.fromB = bufReader([]byte{4, 4, 0, 0x1e}) // the key A
		go func() { _, _ = s.browser.Write([]byte("a picture")) }()
		time.Sleep(10 * time.Second)
		if err := s.fromBrowser(); err == nil || !strings.Contains(err.Error(), "takes no pictures") {
			t.Error(err)
		}
		_ = page.Close()
	})
}

// The desktop gets the name that this server gives the computer, whatever the
// browser says.
func TestClientName(t *testing.T) {
	for name, want := range map[string]string{"": "the computer 15", "platypus-a1b2c3": "platypus-a1b2c3", "short": "short", "longer than a name is": "longer than a n"} {
		raw := connectMessage(800, 600, 0)
		before := len(raw)
		size, err := readConnect(raw, name)
		if err != nil || size.Width != 800 || len(raw) != before {
			t.Fatal(size, err)
		}
		if field := append(utf16le(want), make([]byte, 32-2*len(want))...); !bytes.Contains(raw, append(make([]byte, 12), field...)) {
			t.Errorf("%q: %q", name, raw)
		}
	}
	if _, err := readConnect(tpkt(dataHead, []byte{mcsConnect, 0x65}, []byte("..Duca"), []byte{12}, le16(blockCore, 12), le32(0x80004), le16(800, 600)), "x"); err == nil {
		t.Error("a message without the name was taken")
	}
}
