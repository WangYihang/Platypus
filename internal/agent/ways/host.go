package ways

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
)

// certificate is that of the agent. It is read again now and then, as it is
// renewed while the agent runs.
type certificate struct {
	root  string
	name  string
	roots *x509.CertPool

	mu   sync.Mutex
	cert *tls.Certificate
	read time.Time
}

const readAgain = time.Minute

func newCertificate(root string) (*certificate, error) {
	c := &certificate{root: root, roots: x509.NewCertPool()}
	id, err := agent.LoadActiveIdentity(root)
	if err != nil {
		return nil, err
	}
	if !c.roots.AppendCertsFromPEM(id.CAPEM) {
		return nil, errors.New("relay: the project's CA is not readable")
	}
	cert, err := c.get()
	if err != nil {
		return nil, err
	}
	c.name, err = nameOf(cert.Leaf)
	return c, err
}

func (c *certificate) get() (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cert != nil && time.Since(c.read) < readAgain {
		return c.cert, nil
	}
	id, err := agent.LoadActiveIdentity(c.root)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(id.CertPEM)
	if block == nil {
		return nil, errors.New("relay: the agent's certificate is not readable")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	c.cert = &tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: id.PrivateKey, Leaf: leaf}
	c.read = time.Now()
	return c.cert, nil
}

const mostAddresses = 8

// addresses is where other hosts may reach port on this one.
func addresses(port int) []string {
	var list []string
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || ofContainers(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if ok && n.IP.IsGlobalUnicast() && len(list) < mostAddresses {
				list = append(list, net.JoinHostPort(n.IP.String(), strconv.Itoa(port)))
			}
		}
	}
	return list
}

// ofContainers: such networks have the same addresses on many hosts, and none
// is reached from another.
func ofContainers(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "cni", "flannel", "cali", "podman"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
