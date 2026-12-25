// Package joinkey is what a new host and the hosts of a project share about a
// join key (#680): its text, and how each side proves to have it. See
// docs/design/join-key.md.
package joinkey

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/link"
)

// Prefix begins every join key, so that people and scanners know one.
const Prefix = "pjoin_"

// Limits of a key.
const (
	MostAddrs = 8
	mostText  = 4 << 10
	// Port is where hosts answer if an address names none.
	Port = 7420
)

// Key is what the text of a join key says.
type Key struct {
	ServerKey string   `json:"k"`           // the server's Noise key, as in link.ParseServerKey
	Token     string   `json:"t"`           // the enrollment token that the key is
	Server    string   `json:"s,omitempty"` // host:port, "" to find it through a host
	Addrs     []string `json:"a,omitempty"` // host:port of hosts to ask, besides those found
}

// ErrMalformed says nothing of the text, which is a secret.
var ErrMalformed = errors.New("this is no join key: it begins with " + Prefix + " and has to be copied as a whole")

var token = regexp.MustCompile(`^plt_[a-z2-7]{20}\.[a-z2-7]{20}$`)

// Looks tells whether s is meant to be a join key.
func Looks(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), Prefix) }

// Text is the key to give to a host. It is a secret, so it is not called String: a
// log would print that.
func (k *Key) Text() string {
	b, _ := json.Marshal(k) // strings only
	return Prefix + base64.RawURLEncoding.EncodeToString(b)
}

// Parse is the reverse of Text. Line breaks of a file or a mail do no harm.
func Parse(s string) (*Key, error) {
	s = strings.Join(strings.Fields(s), "")
	b64, ok := strings.CutPrefix(s, Prefix)
	if !ok || len(s) > mostText {
		return nil, ErrMalformed
	}
	b, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return nil, ErrMalformed
	}
	k := &Key{}
	if json.Unmarshal(b, k) != nil || !token.MatchString(k.Token) || len(k.Addrs) > MostAddrs {
		return nil, ErrMalformed
	}
	if _, err := link.ParseServerKey(k.ServerKey); err != nil {
		return nil, ErrMalformed
	}
	for _, a := range k.Addrs {
		if _, err := Addr(a); err != nil {
			return nil, ErrMalformed
		}
	}
	if k.Server != "" && link.CheckEndpoint(k.Server) != nil {
		return nil, ErrMalformed
	}
	return k, nil
}

var hostname = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,251}[A-Za-z0-9])?$`)

// Addr returns the address of a host as host:port, with Port if s has none.
func Addr(s string) (string, error) {
	s = strings.TrimSpace(s)
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		host, port = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]"), strconv.Itoa(Port)
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if ip, ipErr := netip.ParseAddr(host); err != nil || n == 0 || (ipErr != nil && !hostname.MatchString(host)) || ip.Zone() != "" {
		return "", errors.New("not an address of a host, as 10.0.0.5 or 10.0.0.5:7420")
	}
	return net.JoinHostPort(host, port), nil
}
