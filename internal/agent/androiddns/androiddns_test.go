//go:build android || linux

package androiddns

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestQueryResNSendForwardsRawDNSMessage(t *testing.T) {
	queryWire := makeQuery(t, "example.test.", dnsmessage.TypeA, 0x1234)
	want := makeAnswer(t, queryWire, "192.0.2.7")

	old := noResNSend.Load()
	t.Cleanup(func() { noResNSend.Store(old) })
	noResNSend.Store(false)

	sock := startFakeDaemon(t, func(cmd string, c net.Conn) {
		fields := strings.Fields(cmd)
		if len(fields) != 4 || fields[0] != "resnsend" || fields[1] != "0" || fields[2] != "0" {
			t.Errorf("unexpected command %q", cmd)
			return
		}
		q, err := base64.StdEncoding.DecodeString(fields[3])
		if err != nil {
			t.Errorf("bad base64 query: %v", err)
			return
		}
		if string(q) != string(queryWire) {
			t.Errorf("forwarded query differs from input")
		}
		writeResNSendAnswer(t, c, want)
	})
	oldSocket := socketPath
	socketPath = sock
	t.Cleanup(func() { socketPath = oldSocket })

	got, err := query(context.Background(), queryWire)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("answer mismatch: got %x want %x", got, want)
	}
}

func TestResolverLookupHostThroughResNSend(t *testing.T) {
	old := noResNSend.Load()
	t.Cleanup(func() { noResNSend.Store(old) })
	noResNSend.Store(false)

	sock := startFakeDaemon(t, func(cmd string, c net.Conn) {
		fields := strings.Fields(cmd)
		if len(fields) != 4 || fields[0] != "resnsend" {
			t.Errorf("unexpected command %q", cmd)
			return
		}
		q, err := base64.StdEncoding.DecodeString(fields[3])
		if err != nil {
			t.Errorf("bad base64 query: %v", err)
			return
		}
		writeResNSendAnswer(t, c, makeAnswerForQuery(t, q))
	})
	oldSocket := socketPath
	socketPath = sock
	t.Cleanup(func() { socketPath = oldSocket })

	r := &net.Resolver{PreferGo: true, Dial: resolverDial}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := r.LookupHost(ctx, "example.test.")
	if err != nil {
		t.Fatalf("LookupHost: %v", err)
	}
	if !containsString(got, "192.0.2.53") {
		t.Fatalf("LookupHost = %v, want 192.0.2.53", got)
	}
}

func TestResolverFallsBackToGetAddrInfoOnOldAndroid(t *testing.T) {
	old := noResNSend.Load()
	t.Cleanup(func() { noResNSend.Store(old) })
	noResNSend.Store(false)

	sock := startFakeDaemon(t, func(cmd string, c net.Conn) {
		if strings.HasPrefix(cmd, "resnsend ") {
			_, _ = c.Write([]byte("500 Command not recognized\x00"))
			return
		}
		fields := strings.Fields(cmd)
		if len(fields) != 8 || fields[0] != "getaddrinfo" || fields[2] != "^" {
			t.Errorf("unexpected command %q", cmd)
			return
		}
		family := uint32(afINET)
		if fields[4] == fmt.Sprint(afINET6) {
			family = afINET6
		}
		var addr netip.Addr
		if family == afINET {
			addr = netip.MustParseAddr("192.0.2.99")
		} else {
			addr = netip.MustParseAddr("2001:db8::99")
		}
		list := appendAddrInfo(nil, family, addr)
		list = binary.BigEndian.AppendUint32(list, 0)
		_, _ = c.Write(append([]byte("222\x00"), list...))
	})
	oldSocket := socketPath
	socketPath = sock
	t.Cleanup(func() { socketPath = oldSocket })

	r := &net.Resolver{PreferGo: true, Dial: resolverDial}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := r.LookupHost(ctx, "legacy.example.")
	if err != nil {
		t.Fatalf("LookupHost: %v", err)
	}
	if !containsString(got, "192.0.2.99") {
		t.Fatalf("LookupHost = %v, want 192.0.2.99", got)
	}
	if !noResNSend.Load() {
		t.Fatal("expected sticky fallback to getaddrinfo")
	}
}

func TestInstallWiresResolverOnlyWithoutResolvConf(t *testing.T) {
	sock := startFakeDaemon(t, func(cmd string, c net.Conn) {
		if strings.HasPrefix(cmd, "resnsend ") {
			reply := makeAnswerForQuery(t, mustDecodeB64(t, strings.Fields(cmd)[3]))
			writeResNSendAnswer(t, c, reply)
		}
	})

	oldResolver := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{}
	t.Cleanup(func() { net.DefaultResolver = oldResolver })

	oldSocket, oldResolv, oldMarker, oldGOOS := socketPath, resolvConfPath, androidMarkerPath, runtimeGOOS
	t.Cleanup(func() {
		socketPath, resolvConfPath, androidMarkerPath, runtimeGOOS = oldSocket, oldResolv, oldMarker, oldGOOS
	})
	socketPath = sock
	resolvConfPath = filepath.Join(t.TempDir(), "missing-resolv.conf")
	androidMarkerPath = filepath.Join(t.TempDir(), "missing-properties")
	runtimeGOOS = "android"

	if !Install() {
		t.Fatal("Install() = false, want true on Android without resolv.conf")
	}
	if !net.DefaultResolver.PreferGo || net.DefaultResolver.Dial == nil {
		t.Fatal("Install() did not configure net.DefaultResolver")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupHost(ctx, "installed.example.")
	if err != nil {
		t.Fatalf("global resolver LookupHost: %v", err)
	}
	if !containsString(addrs, "192.0.2.53") {
		t.Fatalf("global resolver LookupHost = %v", addrs)
	}

	// An existing iOS/Linux resolv.conf means Go's own resolver can
	// work; don't override it.
	net.DefaultResolver = &net.Resolver{}
	resolvConfPath = filepath.Join(t.TempDir(), "resolv.conf")
	if err := writeFile(resolvConfPath, "nameserver 192.0.2.1\n"); err != nil {
		t.Fatal(err)
	}
	if Install() {
		t.Fatal("Install() = true with existing resolv.conf")
	}
	if net.DefaultResolver.Dial != nil {
		t.Fatal("Install() modified resolver despite existing resolv.conf")
	}
}

func TestInstallDoesNothingOffAndroid(t *testing.T) {
	sock := startFakeDaemon(t, func(string, net.Conn) {})
	oldResolver := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{}
	t.Cleanup(func() { net.DefaultResolver = oldResolver })

	oldSocket, oldResolv, oldMarker, oldGOOS := socketPath, resolvConfPath, androidMarkerPath, runtimeGOOS
	t.Cleanup(func() {
		socketPath, resolvConfPath, androidMarkerPath, runtimeGOOS = oldSocket, oldResolv, oldMarker, oldGOOS
	})
	socketPath = sock
	resolvConfPath = filepath.Join(t.TempDir(), "missing-resolv.conf")
	androidMarkerPath = filepath.Join(t.TempDir(), "missing-properties")
	runtimeGOOS = "linux"

	if Install() {
		t.Fatal("Install() = true on Linux without Android marker")
	}
	if net.DefaultResolver.Dial != nil {
		t.Fatal("Install() modified Linux resolver")
	}
}

func TestQuerySurfacesDaemonErrno(t *testing.T) {
	old := noResNSend.Load()
	t.Cleanup(func() { noResNSend.Store(old) })
	noResNSend.Store(false)

	// A daemon that answers with -EACCES.
	sock := startFakeDaemon(t, func(cmd string, c net.Conn) {
		var head [4]byte
		binary.BigEndian.PutUint32(head[:], 0xfffffff3) // -13 (EACCES)
		_, _ = c.Write(head[:])
	})
	oldSocket := socketPath
	socketPath = sock
	t.Cleanup(func() { socketPath = oldSocket })
	_, err := query(context.Background(), makeQuery(t, "errno.example.", dnsmessage.TypeA, 1))
	if err == nil || !strings.Contains(err.Error(), "dnsproxyd error -13") {
		t.Fatalf("err = %v, want dnsproxyd error -13", err)
	}
}

func TestValidGetAddrInfoName(t *testing.T) {
	good := []string{"example.test", "_srv.example.test", "a-b.c"}
	for _, n := range good {
		if !validGetAddrInfoName(n) {
			t.Errorf("validGetAddrInfoName(%q) = false", n)
		}
	}
	bad := []string{"", "has space", "quote\"x", "back\\slash", "caret^x", "high\x7f", "line\nbreak"}
	for _, n := range bad {
		if validGetAddrInfoName(n) {
			t.Errorf("validGetAddrInfoName(%q) = true", n)
		}
	}
}

func TestQueryReturnsUnknownCommandSentinel(t *testing.T) {
	old := noResNSend.Load()
	t.Cleanup(func() { noResNSend.Store(old) })
	noResNSend.Store(false)

	sock := startFakeDaemon(t, func(cmd string, c net.Conn) {
		_, _ = c.Write([]byte("500 Command not recognized\x00"))
	})
	oldSocket := socketPath
	socketPath = sock
	t.Cleanup(func() { socketPath = oldSocket })

	_, err := queryResNSend(context.Background(), makeQuery(t, "old.android.", dnsmessage.TypeA, 9))
	if !errors.Is(err, errUnknownCommand) {
		t.Fatalf("err = %v, want errUnknownCommand", err)
	}
}

func startFakeDaemon(t *testing.T, handle func(cmd string, c net.Conn)) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "dnsproxyd")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, maxCmdSize)
				n, err := c.Read(buf)
				if err != nil || n == 0 {
					return
				}
				cmd := string(buf[:n])
				if i := strings.IndexByte(cmd, 0); i >= 0 {
					cmd = cmd[:i]
				}
				handle(cmd, c)
			}(c)
		}
	}()
	return sock
}

func makeQuery(t *testing.T, name string, typ dnsmessage.Type, id uint16) []byte {
	t.Helper()
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, RecursionDesired: true})
	b.EnableCompression()
	if err := b.StartQuestions(); err != nil {
		t.Fatal(err)
	}
	q := dnsmessage.Question{Name: dnsmessage.MustNewName(name), Type: typ, Class: dnsmessage.ClassINET}
	if err := b.Question(q); err != nil {
		t.Fatal(err)
	}
	wire, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func makeAnswer(t *testing.T, queryWire []byte, ip string) []byte {
	t.Helper()
	var p dnsmessage.Parser
	hdr, err := p.Start(queryWire)
	if err != nil {
		t.Fatal(err)
	}
	q, err := p.Question()
	if err != nil {
		t.Fatal(err)
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{
		ID: hdr.ID, Response: true, RecursionDesired: true, RecursionAvailable: true,
	})
	b.EnableCompression()
	if err := b.StartQuestions(); err != nil {
		t.Fatal(err)
	}
	if err := b.Question(q); err != nil {
		t.Fatal(err)
	}
	if err := b.StartAnswers(); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddr(ip)
	rh := dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60}
	if err := b.AResource(rh, dnsmessage.AResource{A: addr.As4()}); err != nil {
		t.Fatal(err)
	}
	ans, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return ans
}

func makeAnswerForQuery(t *testing.T, queryWire []byte) []byte {
	t.Helper()
	var p dnsmessage.Parser
	hdr, err := p.Start(queryWire)
	if err != nil {
		t.Fatal(err)
	}
	q, err := p.Question()
	if err != nil {
		t.Fatal(err)
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{
		ID: hdr.ID, Response: true, RecursionAvailable: true,
	})
	b.EnableCompression()
	if err := b.StartQuestions(); err != nil {
		t.Fatal(err)
	}
	if err := b.Question(q); err != nil {
		t.Fatal(err)
	}
	if err := b.StartAnswers(); err != nil {
		t.Fatal(err)
	}
	rh := dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60}
	switch q.Type {
	case dnsmessage.TypeA:
		if err := b.AResource(rh, dnsmessage.AResource{A: [4]byte{192, 0, 2, 53}}); err != nil {
			t.Fatal(err)
		}
	case dnsmessage.TypeAAAA:
		var aaaa [16]byte
		copy(aaaa[:], netip.MustParseAddr("2001:db8::53").AsSlice())
		if err := b.AAAAResource(rh, dnsmessage.AAAAResource{AAAA: aaaa}); err != nil {
			t.Fatal(err)
		}
	}
	ans, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return ans
}

func writeResNSendAnswer(t *testing.T, c net.Conn, ans []byte) {
	t.Helper()
	var msg [8]byte
	binary.BigEndian.PutUint32(msg[:4], 0) // rcode
	binary.BigEndian.PutUint32(msg[4:], uint32(len(ans)))
	if _, err := c.Write(append(msg[:], ans...)); err != nil {
		t.Errorf("write answer: %v", err)
	}
}

func appendAddrInfo(buf []byte, family uint32, addr netip.Addr) []byte {
	buf = binary.BigEndian.AppendUint32(buf, 1)
	buf = binary.BigEndian.AppendUint32(buf, 0)
	buf = binary.BigEndian.AppendUint32(buf, family)
	buf = binary.BigEndian.AppendUint32(buf, sockStream)
	buf = binary.BigEndian.AppendUint32(buf, 0)
	var sa []byte
	if family == afINET {
		sa = make([]byte, 16)
		ip := addr.As4()
		copy(sa[4:8], ip[:])
	} else {
		sa = make([]byte, 28)
		ip := addr.As16()
		copy(sa[8:24], ip[:])
	}
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(sa)))
	buf = append(buf, sa...)
	buf = binary.BigEndian.AppendUint32(buf, 0) // empty canonical name
	return buf
}

func mustDecodeB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
