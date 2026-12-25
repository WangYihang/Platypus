package relay

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/ipv4"

	"github.com/WangYihang/Platypus/internal/joinkey"
)

// A host without a way asks the networks it is in who else is there. The
// question and the answer say nothing about the project; who answers proves
// itself later, by its certificate.
const (
	searchGroup  = "239.255.74.20"
	searchPort   = 7420
	searchAsk    = "platypus?"
	searchSay    = "platypus!" // and the port of the relay
	searchOften  = 10          // times every second, as neighbours may just be starting, and then less
	searchMost   = 20 * time.Second
	answersASec  = 20
	interfacesIn = time.Minute // how often new networks are looked for
)

// Search answers those that search, while this host carries others by port, and
// searches itself while it has no way. It returns when ctx ends.
func (r *Relay) Search(ctx context.Context, port int) error {
	c, err := net.ListenPacket("udp4", ":"+strconv.Itoa(searchPort)) //nolint:gosec // G102: it is for all networks of the host
	if err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	p := ipv4.NewPacketConn(c)
	_ = p.SetMulticastTTL(1)
	_ = p.SetMulticastLoopback(false)
	s := &searcher{r: r, p: p, port: port, group: &net.UDPAddr{IP: net.ParseIP(searchGroup), Port: searchPort}}
	go s.ask(ctx)
	return s.answer(ctx)
}

type searcher struct {
	r     *Relay
	p     *ipv4.PacketConn
	port  int
	group *net.UDPAddr
}

func (s *searcher) ask(ctx context.Context) {
	wait, tries := time.Second, 0
	var joined time.Time
	for {
		lost := s.r.lost()
		if lost || time.Since(joined) > interfacesIn {
			joined = time.Now()
			s.each(lost)
		}
		switch tries++; {
		case !lost:
			wait, tries = time.Second, 0 // how soon it notices that the way is lost
		case s.r.resting():
			wait = s.r.cfg.Rest
		case tries > searchOften:
			wait = min(2*wait, searchMost)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait/2 + rand.N(wait/2)): //nolint:gosec // G404: spreads load
		}
	}
}

// each joins the group in every network, and asks there if question is set.
func (s *searcher) each(question bool) {
	all, err := net.Interfaces()
	if err != nil {
		return
	}
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		_ = s.p.JoinGroup(&i, s.group) // an error if it is in already
		if question && s.p.SetMulticastInterface(&i) == nil {
			_, _ = s.p.WriteTo([]byte(searchAsk), nil, s.group)
		}
	}
}

func (s *searcher) answer(ctx context.Context) error {
	b := make([]byte, 64)
	left, second := 0, time.Time{}
	var asked questions
	var own []*net.IPNet // asked for once a second and not for each packet
	for {
		n, _, from, err := s.p.ReadFrom(b)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if time.Since(second) > time.Second {
			left, second, own, asked = answersASec, time.Now(), networks(), questions{}
		}
		a, ok := from.(*net.UDPAddr)
		if err != nil || !ok || !near(own, a.IP) {
			continue
		}
		text := string(b[:n])
		port, said := strings.CutPrefix(text, searchSay)
		switch {
		case joinkey.Asks(b[:n]):
			s.answerJoin(&asked, a, b[:n])
		case said:
			s.found(a.IP, port)
		case text == searchAsk && left > 0 && s.r.carries():
			left--
			_, _ = s.p.WriteTo([]byte(searchSay+strconv.Itoa(s.port)), nil, a)
		}
	}
}

// answerJoin answers the question of a new host with a key, if it is to be.
func (s *searcher) answerJoin(asked *questions, a *net.UDPAddr, question []byte) {
	if say := asked.answer(s.r, a.IP, question, s.port); say != nil {
		_, _ = s.p.WriteTo(say, nil, a)
	}
}

func (s *searcher) found(ip net.IP, port string) {
	if _, err := strconv.ParseUint(port, 10, 16); err == nil && s.r.lost() {
		s.r.Add(net.JoinHostPort(ip.String(), port))
	}
}

// networks returns those of this host, with its address in each.
func networks() []*net.IPNet {
	addrs, _ := net.InterfaceAddrs()
	var own []*net.IPNet
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			own = append(own, n)
		}
	}
	return own
}

// near tells whether ip is in one of the networks own, but not this host.
func near(own []*net.IPNet, ip net.IP) bool {
	in := false
	for _, n := range own {
		if n.IP.Equal(ip) {
			return false
		}
		in = in || n.Contains(ip)
	}
	return in
}

func (r *Relay) lost() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now == nil
}

func (r *Relay) carries() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.carry
}
