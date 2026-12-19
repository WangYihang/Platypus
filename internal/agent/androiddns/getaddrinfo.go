//go:build android || linux

package androiddns

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

// Values from bionic's <sys/socket.h> and <netdb.h>; identical on every
// Android ABI.
const (
	afINET     = 2
	afINET6    = 10
	sockStream = 1

	eaiNODATA = 7
	eaiNONAME = 8

	codeDnsProxyQueryResult     = "222"
	codeDnsProxyOperationFailed = "401"

	maxSockaddrLen  = 128
	maxCanonNameLen = 1024
)

var eaiNames = map[int32]string{
	1: "EAI_ADDRFAMILY", 2: "EAI_AGAIN", 3: "EAI_BADFLAGS", 4: "EAI_FAIL",
	5: "EAI_FAMILY", 6: "EAI_MEMORY", 7: "EAI_NODATA", 8: "EAI_NONAME",
	9: "EAI_SERVICE", 10: "EAI_SOCKTYPE", 11: "EAI_SYSTEM", 12: "EAI_BADHINTS",
	13: "EAI_PROTOCOL", 14: "EAI_OVERFLOW",
}

// queryGetAddrInfo is the Android <= 9 fallback: netd's getaddrinfo
// command only returns addresses, not a raw DNS message, so we parse
// the A/AAAA question and synthesize a DNS reply.
func queryGetAddrInfo(ctx context.Context, msg []byte) ([]byte, error) {
	var p dnsmessage.Parser
	hdr, err := p.Start(msg)
	if err != nil {
		return nil, fmt.Errorf("androiddns: parsing query: %w", err)
	}
	q, err := p.Question()
	if err != nil {
		return nil, fmt.Errorf("androiddns: parsing question: %w", err)
	}
	family, err := familyForType(q.Type)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(q.Name.String(), ".")
	if !validGetAddrInfoName(name) {
		return nil, fmt.Errorf("androiddns: invalid name %q", name)
	}
	cmd := fmt.Sprintf("getaddrinfo %s ^ 0 %d %d 0 0", name, family, sockStream)
	r, err := sendCommand(ctx, cmd)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	rcode, addrs, err := readGetAddrInfoReply(r)
	if err != nil {
		return nil, err
	}
	return buildDNSAnswer(hdr, q, rcode, addrs)
}

func familyForType(t dnsmessage.Type) (int, error) {
	switch t {
	case dnsmessage.TypeA:
		return afINET, nil
	case dnsmessage.TypeAAAA:
		return afINET6, nil
	default:
		return 0, fmt.Errorf("androiddns: this Android version's dnsproxyd can only answer A and AAAA queries, not %v", t)
	}
}

func validGetAddrInfoName(name string) bool {
	if name == "" {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return r <= ' ' || r >= 0x7f || r == '"' || r == '\\' || r == '^'
	})
}

func readGetAddrInfoReply(r *reply) (dnsmessage.RCode, []netip.Addr, error) {
	switch string(r.head[:3]) {
	case codeDnsProxyQueryResult:
		addrs, err := readAddrInfoList(r)
		return dnsmessage.RCodeSuccess, addrs, err
	case codeDnsProxyOperationFailed:
		rcode, err := readGetAddrInfoFailure(r)
		return rcode, nil, err
	default:
		return 0, nil, r.textError()
	}
}

func readGetAddrInfoFailure(r *reply) (dnsmessage.RCode, error) {
	var buf [8]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return 0, fmt.Errorf("androiddns: reading getaddrinfo error: %w", err)
	}
	if n := binary.BigEndian.Uint32(buf[:4]); n != 4 {
		return 0, fmt.Errorf("androiddns: bogus getaddrinfo error length %d", n)
	}
	switch eai := int32(binary.LittleEndian.Uint32(buf[4:])); eai {
	case eaiNONAME:
		return dnsmessage.RCodeNameError, nil
	case eaiNODATA:
		return dnsmessage.RCodeSuccess, nil
	default:
		return 0, fmt.Errorf("androiddns: getaddrinfo failed: %s (%d)", eaiNames[eai], eai)
	}
}

func buildDNSAnswer(hdr dnsmessage.Header, q dnsmessage.Question, rcode dnsmessage.RCode, addrs []netip.Addr) ([]byte, error) {
	b := dnsmessage.NewBuilder(make([]byte, 0, 512), dnsmessage.Header{
		ID:                 hdr.ID,
		Response:           true,
		RecursionDesired:   hdr.RecursionDesired,
		RecursionAvailable: true,
		RCode:              rcode,
	})
	b.EnableCompression()
	if err := b.StartQuestions(); err != nil {
		return nil, err
	}
	if err := b.Question(q); err != nil {
		return nil, err
	}
	if err := b.StartAnswers(); err != nil {
		return nil, err
	}
	rh := dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class}
	for _, a := range addrs {
		if err := addAddressAnswer(&b, rh, q.Type, a); err != nil {
			return nil, err
		}
	}
	return b.Finish()
}

func addAddressAnswer(b *dnsmessage.Builder, rh dnsmessage.ResourceHeader, qt dnsmessage.Type, a netip.Addr) error {
	switch {
	case a.Is4() && qt == dnsmessage.TypeA:
		return b.AResource(rh, dnsmessage.AResource{A: a.As4()})
	case a.Is6() && qt == dnsmessage.TypeAAAA:
		return b.AAAAResource(rh, dnsmessage.AAAAResource{AAAA: a.As16()})
	default:
		return nil
	}
}

// readAddrInfoList parses netd's getaddrinfo success reply
// (DnsProxyListener.cpp sendaddrinfo) into unique addresses.
func readAddrInfoList(r io.Reader) ([]netip.Addr, error) {
	var addrs []netip.Addr
	for {
		more, err := readBE32(r)
		if err != nil {
			return nil, fmt.Errorf("androiddns: reading addrinfo marker: %w", err)
		}
		if more == 0 {
			return addrs, nil
		}
		if more != 1 {
			return nil, fmt.Errorf("androiddns: unsupported getaddrinfo reply layout (marker %d); Android 6.0 or later is required", more)
		}
		a, ok, err := readAddrInfoEntry(r)
		if err != nil {
			return nil, err
		}
		if ok && !slices.Contains(addrs, a) {
			addrs = append(addrs, a)
		}
	}
}

func readAddrInfoEntry(r io.Reader) (netip.Addr, bool, error) {
	var fields [4]uint32 // ai_flags, ai_family, ai_socktype, ai_protocol
	for i := range fields {
		v, err := readBE32(r)
		if err != nil {
			return netip.Addr{}, false, fmt.Errorf("androiddns: reading addrinfo field: %w", err)
		}
		fields[i] = v
	}
	sa, err := readLenData(r, "sockaddr", maxSockaddrLen)
	if err != nil {
		return netip.Addr{}, false, err
	}
	if _, err := readLenData(r, "canonical name", maxCanonNameLen); err != nil {
		return netip.Addr{}, false, err
	}
	a, ok := sockaddrAddr(fields[1], sa)
	return a, ok, nil
}

func readLenData(r io.Reader, what string, maxLen uint32) ([]byte, error) {
	n, err := readBE32(r)
	if err != nil {
		return nil, fmt.Errorf("androiddns: reading %s length: %w", what, err)
	}
	if n > maxLen {
		return nil, fmt.Errorf("androiddns: bogus %s length %d", what, n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, fmt.Errorf("androiddns: reading %s: %w", what, err)
	}
	return buf, nil
}

func sockaddrAddr(family uint32, sa []byte) (netip.Addr, bool) {
	switch {
	case family == afINET && len(sa) >= 8:
		return netip.AddrFrom4([4]byte(sa[4:8])), true
	case family == afINET6 && len(sa) >= 24:
		return netip.AddrFrom16([16]byte(sa[8:24])), true
	default:
		return netip.Addr{}, false
	}
}

var errNoPendingQuery = errors.New("androiddns: read with no complete query written")
