// Package stun asks for and tells the address a UDP packet comes from: the
// binding question of STUN (RFC 8489), and nothing else of it.
package stun

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
)

const (
	headerSize = 20
	cookie     = 0x2112A442

	bindingRequest = 0x0001
	bindingSuccess = 0x0101

	attrMappedAddress    = 0x0001
	attrXORMappedAddress = 0x0020
	// attrSoftware fills a request up; every server may ignore it.
	attrSoftware = 0x8022

	familyV4, familyV6 = 1, 2

	// The answer with an IPv6 address, the longest there is.
	maxAnswer = headerSize + 4 + 20
	maxPacket = 1500
)

// ID tells which answer belongs to which question.
type ID [12]byte

var errNotAnswer = errors.New("not an answer to the question")

// request is a question as long as the longest answer: a server of ours never
// sends more than it got.
func request(id ID) []byte {
	b := header(bindingRequest, maxAnswer-headerSize, id)
	b = binary.BigEndian.AppendUint16(b, attrSoftware)
	b = binary.BigEndian.AppendUint16(b, maxAnswer-headerSize-4)
	return append(b, bytes.Repeat([]byte{' '}, maxAnswer-len(b))...)
}

func header(kind, length uint16, id ID) []byte {
	b := make([]byte, 0, maxAnswer)
	b = binary.BigEndian.AppendUint16(b, kind)
	b = binary.BigEndian.AppendUint16(b, length)
	b = binary.BigEndian.AppendUint32(b, cookie)
	return append(b, id[:]...)
}

// message splits a packet; ok is false if it is no STUN of kind.
func message(b []byte, kind uint16) (id ID, attrs []byte, ok bool) {
	if len(b) < headerSize || binary.BigEndian.Uint16(b) != kind || binary.BigEndian.Uint32(b[4:]) != cookie ||
		int(binary.BigEndian.Uint16(b[2:])) != len(b)-headerSize || len(b)%4 != 0 {
		return id, nil, false
	}
	return ID(b[8:headerSize]), b[headerSize:], true
}

// answer is what a server says to the packet b from addr; nil: nothing. It is
// never longer than b.
func answer(b []byte, from netip.AddrPort) []byte {
	id, _, ok := message(b, bindingRequest)
	if !ok {
		return nil
	}
	ip := from.Addr().Unmap().AsSlice()
	family := byte(familyV4)
	if len(ip) == 16 {
		family = familyV6
	}
	out := header(bindingSuccess, uint16(8+len(ip)), id)
	mask := bytes.Clone(out[4:headerSize]) // the cookie and the id
	out = binary.BigEndian.AppendUint16(out, attrXORMappedAddress)
	out = binary.BigEndian.AppendUint16(out, uint16(4+len(ip)))
	out = append(out, 0, family)
	out = binary.BigEndian.AppendUint16(out, from.Port()^(cookie>>16))
	for i, x := range ip {
		out = append(out, x^mask[i])
	}
	if len(out) > len(b) {
		return nil
	}
	return out
}

// parseAnswer reads the address out of the answer to the question id.
func parseAnswer(b []byte, id ID) (netip.AddrPort, error) {
	got, attrs, ok := message(b, bindingSuccess)
	if !ok || got != id {
		return netip.AddrPort{}, errNotAnswer
	}
	var plain netip.AddrPort // of a server from before RFC 5389
	for len(attrs) >= 4 {
		kind, n := binary.BigEndian.Uint16(attrs), int(binary.BigEndian.Uint16(attrs[2:]))
		if n > len(attrs)-4 {
			break
		}
		switch value := attrs[4 : 4+n]; kind {
		case attrXORMappedAddress:
			if a, ok := address(value, b[4:headerSize]); ok {
				return a, nil
			}
		case attrMappedAddress:
			plain, _ = address(value, make([]byte, 16))
		}
		attrs = attrs[min(4+(n+3)/4*4, len(attrs)):]
	}
	if !plain.IsValid() {
		return plain, errNotAnswer
	}
	return plain, nil
}

func address(v, mask []byte) (netip.AddrPort, bool) {
	if len(v) != 8 && len(v) != 20 || v[1] == familyV4 != (len(v) == 8) {
		return netip.AddrPort{}, false
	}
	port := binary.BigEndian.Uint16(v[2:]) ^ binary.BigEndian.Uint16(mask)
	ip := bytes.Clone(v[4:])
	for i := range ip {
		ip[i] ^= mask[i]
	}
	a, ok := netip.AddrFromSlice(ip)
	return netip.AddrPortFrom(a.Unmap(), port), ok
}
