//go:build linux

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Experiment 3: 30 hosts, or -hosts, in three networks, one behind the other.
//
//	net0: server, g1, g2      netA: g1, g2, a1…a10
//	netB: a1, a2, b1…b10      netC: b1, b2, c1…c8
//
// No host passes packets on, so a host in netC needs three others. Things are
// broken, and the time is measured until every host that has a chain of living
// hosts to the server answers the server again, and goes on doing so.

type host struct {
	name string
	nets []string // of net0, netA, …
}

func healHosts(small bool, n int) []host {
	out := []host{{"g1", []string{"0", "a"}}, {"g2", []string{"0", "a"}}}
	add := func(name string, n int, own, next string) {
		for i := 1; i <= n; i++ {
			h := host{fmt.Sprint(name, i), []string{own}}
			if i <= 2 && next != "" {
				h.nets = append(h.nets, next)
			}
			out = append(out, h)
		}
	}
	if small {
		add("a", 6, "a", "b")
		add("b", 3, "b", "c")
		add("c", 2, "c", "")
		return out
	}
	add("a", n/3, "a", "b")
	add("b", n/3, "b", "c")
	add("c", n-2-n/3*2, "c", "")
	return out
}

const (
	pulse   = 200 * time.Millisecond
	gapMost = 700 * time.Millisecond // a longer one is an outage
)

// --- the server: who answers ----------------------------------------------

type pulseOf struct {
	Last  time.Time // the last answer
	Since time.Time // the end of the last outage
	Links int
}

func runWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ExitOnError)
	listen := fs.String("listen", ":9443", "")
	sock := fs.String("state", "", "unix socket that tells who answers")
	_ = fs.Parse(args)
	s, err := newLabServer(*listen)
	if err != nil {
		return err
	}
	s.pulses = map[string]*pulseOf{}
	_ = os.Remove(*sock)
	l, err := net.Listen("unix", *sock)
	if err != nil {
		return err
	}
	return http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { //nolint:gosec // G114: the lab's own socket
		s.mu.Lock()
		defer s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(s.pulses)
	}))
}

// feel asks a host for a sign of life again and again, as long as sess lives.
func (s *labServer) feel(who string, sess *link.Session) {
	st, err := sess.OpenContext(context.Background(), v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, []byte(streamEcho), "")
	if err != nil {
		return
	}
	defer func() { _ = st.Close() }()
	s.mu.Lock()
	p := s.pulses[who]
	if p == nil {
		p = &pulseOf{}
		s.pulses[who] = p
	}
	p.Links++
	s.mu.Unlock()
	b := make([]byte, 8)
	for {
		if _, err := st.Write(b); err != nil {
			return
		}
		if _, err := io.ReadFull(st, b); err != nil {
			return
		}
		now := time.Now()
		s.mu.Lock()
		if now.Sub(p.Last) > gapMost {
			p.Since = now
		}
		p.Last = now
		s.mu.Unlock()
		time.Sleep(pulse)
	}
}

// --- the lab ----------------------------------------------------------------

type heal struct {
	dir   string
	other string // a program that finds the ways in place of "node"
	hosts []host
	procs map[string][]*exec.Cmd
	addr  string // of the server
	most  time.Duration
	quiet time.Duration // without an outage: it has settled
	long  time.Duration // how long a network or the server is away
	bad   int           // cases that failed or took longer than most
}

func sh(format string, a ...any) error {
	out, err := exec.Command("sh", "-ec", fmt.Sprintf(format, a...)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", fmt.Sprintf(format, a...), err, out)
	}
	return nil
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func (h *heal) up() error {
	if err := h.keys(); err != nil {
		return err
	}
	for _, n := range []string{"0", "a", "b", "c"} {
		must(sh("ip link add hbr%s type bridge mcast_snooping 0; ip link set hbr%s up", n, n))
	}
	must(sh("ip netns add h-srv; ip -n h-srv link set lo up"))
	must(h.join("srv", "0", 0))
	for i, x := range h.hosts {
		must(sh("ip netns add h-%s; ip -n h-%s link set lo up; ip netns exec h-%s sysctl -qw net.ipv4.ip_forward=0", x.name, x.name, x.name))
		for _, n := range x.nets {
			must(h.join(x.name, n, i+1))
		}
	}
	return nil
}

func (h *heal) join(name, net string, i int) error {
	return sh("ip link add h%s%s type veth peer name net%s netns h-%s; ip link set h%s%s master hbr%s up; ip -n h-%s addr add %s/16 dev net%s; ip -n h-%s link set net%s up; ip -n h-%s route add 239.0.0.0/8 dev net%s 2>/dev/null || true",
		name, net, net, name, name, net, net, name, address(net, i), net, name, net, name, net)
}

func (h *heal) down() {
	for name := range h.procs {
		h.kill(name)
	}
	for _, x := range append(h.hosts, host{name: "srv"}) {
		_ = sh("ip netns del h-%s", x.name)
	}
	for _, n := range []string{"0", "a", "b", "c"} {
		_ = sh("ip link del hbr%s", n)
	}
}

// keys makes a project's CA and a certificate for each host.
func (h *heal) keys() error {
	must(os.MkdirAll(filepath.Join(h.dir, "log"), 0o700))
	cpub, ckey, _ := ed25519.GenerateKey(rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "project"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	cder, err := x509.CreateCertificate(rand.Reader, ca, ca, cpub, ckey)
	if err != nil {
		return err
	}
	must(os.WriteFile(filepath.Join(h.dir, "ca.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cder}), 0o600))
	for i, x := range h.hosts {
		pub, key, _ := ed25519.GenerateKey(rand.Reader)
		t := &x509.Certificate{SerialNumber: big.NewInt(int64(i + 2)), Subject: pkix.Name{CommonName: x.name}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}}
		der, err := x509.CreateCertificate(rand.Reader, t, ca, pub, ckey)
		if err != nil {
			return err
		}
		k, _ := x509.MarshalPKCS8PrivateKey(key)
		b := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k})...)
		must(os.WriteFile(filepath.Join(h.dir, x.name+".pem"), b, 0o600))
	}
	return nil
}

func (h *heal) start(name string, prog string, args ...string) {
	f, err := os.OpenFile(filepath.Join(h.dir, "log", name+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	must(err)
	defer func() { _ = f.Close() }()
	c := exec.Command("ip", append([]string{"netns", "exec", "h-" + name, prog}, args...)...)
	c.Stdout, c.Stderr = f, f
	must(c.Start())
	go func() { _ = c.Wait() }()
	h.procs[name] = append(h.procs[name], c)
}

func (h *heal) kill(names ...string) {
	for _, name := range names {
		for _, c := range h.procs[name] {
			_ = c.Process.Signal(syscall.SIGKILL)
		}
	}
	for _, name := range names { // its port has to be free for the next one
		for _, c := range h.procs[name] {
			for syscall.Kill(c.Process.Pid, 0) == nil {
				time.Sleep(time.Millisecond)
			}
		}
		delete(h.procs, name)
	}
}

func (h *heal) startServer() {
	self, _ := os.Executable()
	if h.other != "" {
		h.start("srv", h.other, "-id", "srv", "-peers", h.near("srv"), "-hosts", strings.Join(h.names(), ","), "-state", filepath.Join(h.dir, "state.sock"))
		return
	}
	h.start("srv", self, "watch", "-listen", ":9443", "-state", filepath.Join(h.dir, "state.sock"))
}

func (h *heal) startHost(name string, more ...string) {
	if h.other != "" {
		h.start(name, h.other, "-id", name, "-peers", h.near(name))
		return
	}
	self, _ := os.Executable()
	args := []string{"node", "-id", name, "-server", h.addr, "-keys", h.dir, "-state", filepath.Join(h.dir, name+".peers")}
	if name[0] == 'g' { // or a lie could not be better than the truth
		args = append(args, "-far", "20ms")
	}
	h.start(name, self, append(args, more...)...)
}

// near is the addresses of all that share a network with name.
func (h *heal) near(name string) string {
	all := append([]host{{"srv", []string{"0"}}}, h.hosts...)
	nets := all[slices.IndexFunc(all, func(x host) bool { return x.name == name })].nets
	var out []string
	for i, x := range all {
		for _, n := range x.nets {
			if x.name != name && slices.Contains(nets, n) {
				out = append(out, address(n, i))
			}
		}
	}
	return strings.Join(out, ",")
}

// address is that of the host number i, the server being 0.
func address(net string, i int) string {
	if i > 0 {
		i += 8
	}
	return fmt.Sprintf("10.%d.%d.%d", 50+strings.Index("0abc", net), i/250, i%250+1)
}

func (h *heal) state() map[string]pulseOf {
	c := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) {
		return net.Dial("unix", filepath.Join(h.dir, "state.sock"))
	}}}
	resp, err := c.Get("http://lab/")
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	out := map[string]pulseOf{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

// settle waits until all of want answer without an outage for a while, and
// returns how long after begin each was back; 0 is one that never was away.
func (h *heal) settle(begin time.Time, want []string, most time.Duration) ([]time.Duration, error) {
	for {
		time.Sleep(250 * time.Millisecond)
		st := h.state()
		now := time.Now()
		var took []time.Duration
		var missing []string
		for _, w := range want {
			p := st[w]
			if now.Sub(p.Last) > gapMost+pulse || now.Sub(p.Since) < h.quiet || now.Sub(begin) < h.quiet {
				missing = append(missing, w)
				continue
			}
			took = append(took, max(0, p.Since.Sub(begin)))
		}
		if len(missing) == 0 {
			slices.Sort(took)
			return took, nil
		}
		if now.Sub(begin) > most {
			return took, fmt.Errorf("not settled after %s: %s", most, strings.Join(missing, " "))
		}
	}
}

func (h *heal) names(without ...string) []string {
	var out []string
	for _, x := range h.hosts {
		if !slices.Contains(without, x.name) {
			out = append(out, x.name)
		}
	}
	return out
}

func (h *heal) cable(name, net, state string) { must(sh("ip link set h%s%s %s", name, net, state)) }

// busiest is the gateway that most connections go through.
func (h *heal) busiest() string {
	count := func(g string) int {
		out, _ := exec.Command("ip", "netns", "exec", "h-"+g, "ss", "-Htn", "state", "established", "dst", "10.50.0.1").Output()
		return strings.Count(string(out), "\n")
	}
	if count("g1") >= count("g2") {
		return "g1"
	}
	return "g2"
}

type healCase struct {
	name string
	// do breaks something and returns when, and who should be online.
	do   func(h *heal) (time.Time, []string)
	undo func(h *heal) // afterwards; all have to be back before the next case
	own  bool          // only for the hosts' own ways
}

func healCases() []healCase {
	var gone string
	var some []string
	return []healCase{
		{name: "all restarted at once, addresses known", do: func(h *heal) (time.Time, []string) {
			h.kill(h.names()...)
			begin := time.Now()
			for _, n := range h.names() {
				h.startHost(n)
			}
			return begin, h.names()
		}},
		{name: "all restarted at once, addresses lost", own: true, do: func(h *heal) (time.Time, []string) {
			h.kill(h.names()...)
			begin := time.Now()
			for _, n := range h.names() {
				_ = os.Remove(filepath.Join(h.dir, n+".peers"))
				h.startHost(n)
			}
			return begin, h.names()
		}},
		{name: "gateway killed", do: func(h *heal) (time.Time, []string) {
			gone = h.busiest()
			h.kill(gone)
			return time.Now(), h.names(gone)
		}, undo: func(h *heal) { h.startHost(gone) }},
		{name: "gateway without power", do: func(h *heal) (time.Time, []string) {
			gone = h.busiest()
			h.cable(gone, "0", "down")
			h.cable(gone, "a", "down")
			return time.Now(), h.names(gone)
		}, undo: func(h *heal) { h.cable(gone, "0", "up"); h.cable(gone, "a", "up") }},
		{name: "gateway cut from the server only", do: func(h *heal) (time.Time, []string) {
			gone = h.busiest()
			h.cable(gone, "0", "down")
			return time.Now(), h.names()
		}, undo: func(h *heal) { h.cable(gone, "0", "up") }},
		{name: "a quarter of the hosts killed, one of each pair", do: func(h *heal) (time.Time, []string) {
			some = nil
			for _, l := range []string{"g", "a", "b"} {
				some = append(some, fmt.Sprint(l, 1+mrand.IntN(2)))
			}
			for len(some) < min(8, len(h.hosts)/3) {
				if n := h.hosts[mrand.IntN(len(h.hosts))].name; !slices.Contains(some, n) && !strings.HasSuffix(n, "1") && !strings.HasSuffix(n, "2") {
					some = append(some, n)
				}
			}
			h.kill(some...)
			return time.Now(), h.names(some...)
		}, undo: func(h *heal) {
			for _, n := range some {
				h.startHost(n)
			}
		}},
		{name: "network split for a while, then joined", do: func(h *heal) (time.Time, []string) {
			h.cable("a1", "b", "down")
			h.cable("a2", "b", "down")
			time.Sleep(h.long)
			h.cable("a1", "b", "up")
			h.cable("a2", "b", "up")
			return time.Now(), h.names()
		}},
		{name: "server away for a while", do: func(h *heal) (time.Time, []string) {
			h.kill("srv")
			time.Sleep(h.long)
			h.startServer()
			return time.Now(), h.names()
		}},
		liar("drop"), liar("stall"), liar("slow"), liar("circle"),
	}
}

// liar: a3, in the network of the gateways, offers the best of ways.
func liar(how string) healCase {
	return healCase{name: "a host lies: " + how, own: true, do: func(h *heal) (time.Time, []string) {
		h.kill("a3")
		h.startHost("a3", "-lie", how)
		time.Sleep(4 * time.Second)
		// Whoever looks for a way now meets the lie.
		some := slices.DeleteFunc(h.names("a2", "a3", "a9", "a10"), func(n string) bool { return n[0] != 'a' })
		h.kill(some...)
		begin := time.Now()
		for _, n := range some {
			h.startHost(n)
		}
		return begin, h.names("a3")
	}, undo: func(h *heal) { h.kill("a3"); h.startHost("a3") }}
}

func runHeal(args []string) error {
	fs := flag.NewFlagSet("heal", flag.ExitOnError)
	h := &heal{procs: map[string][]*exec.Cmd{}}
	fs.StringVar(&h.dir, "dir", "", "an empty directory")
	fs.StringVar(&h.other, "other", "", "a program that finds the ways in place of relaylab node: -id, -peers, and for the server -hosts and -state")
	runs := fs.Int("runs", 5, "")
	many := fs.Int("hosts", 30, "12 or more; for hundreds the kernel needs room, see net.ipv4.neigh.default.gc_thresh3")
	small := fs.Bool("small", false, "13 hosts and not 30, for CI")
	most := fs.Duration("most", 0, "fail if a repair takes longer; 0 only measures")
	only := fs.String("only", "", "cases with this in their name")
	_ = fs.Parse(args)
	h.hosts, h.most, h.quiet, h.long = healHosts(*small, *many), *most, 12*time.Second, time.Minute
	if *small { // and no liars: they are tested in memory
		h.quiet, h.long = 6*time.Second, 12*time.Second
	}
	h.addr = "10.50.0.1:9443"
	h.down()
	defer h.down()
	if err := h.up(); err != nil {
		return err
	}
	h.startServer()
	begin := time.Now()
	for _, n := range h.names() {
		h.startHost(n)
	}
	took, err := h.settle(begin, h.names(), 2*time.Minute)
	report("first start", took, err)
	if err != nil {
		return errors.New("the first start failed")
	}
	cases := slices.DeleteFunc(healCases(), func(c healCase) bool {
		return !strings.Contains(c.name, *only) || c.own && h.other != "" || *small && strings.Contains(c.name, "lies")
	})
	for run := range *runs {
		for _, c := range cases {
			h.try(run+1, c)
		}
	}
	if h.other == "" {
		h.tryForeign()
	}
	if h.bad > 0 {
		return fmt.Errorf("%d cases failed or took more than %s", h.bad, h.most)
	}
	return nil
}

// try breaks something, measures, and puts it right again.
func (h *heal) try(run int, c healCase) {
	links := h.links()
	begin, want := c.do(h)
	took, err := h.settle(begin, want, 2*time.Minute)
	report(fmt.Sprintf("run %d: %s", run, c.name), took, err)
	most := h.most
	if strings.HasPrefix(c.name, "server") {
		most += 20 * time.Second // hosts wait so long at most, by chance, before they try again
	}
	if err != nil || len(took) > 0 && h.most > 0 && took[len(took)-1] > most {
		h.bad++
	}
	if c.name[0] != 'a' && c.name[0] != 's' {
		fmt.Printf("        links made meanwhile: %d\n", h.links()-links)
	}
	if c.undo != nil {
		c.undo(h)
		if _, err := h.settle(time.Now(), h.names(), 2*time.Minute); err != nil {
			fmt.Println("        and back:", err)
		}
	}
}

// tryForeign starts a host with a certificate of another project.
func (h *heal) tryForeign() {
	foreign := *h
	foreign.dir = filepath.Join(h.dir, "foreign")
	must(os.MkdirAll(foreign.dir, 0o700))
	must(foreign.keys())
	last := h.hosts[len(h.hosts)-1].name
	h.kill(last)
	time.Sleep(time.Second)
	self, _ := os.Executable()
	h.start(last, self, "node", "-id", last, "-server", h.addr, "-keys", foreign.dir, "-state", filepath.Join(h.dir, last+".peers"))
	time.Sleep(h.quiet + 10*time.Second)
	online := time.Since(h.state()[last].Last) < h.quiet
	fmt.Println("a host of another project: online", online)
	if online {
		h.bad++
	}
}

func (h *heal) links() int {
	n := 0
	for _, p := range h.state() {
		n += p.Links
	}
	return n
}

func report(name string, took []time.Duration, err error) {
	away := 0
	for _, t := range took {
		if t > 0 {
			away++
		}
	}
	at := func(q float64) float64 { return took[int(q*float64(len(took)-1))].Seconds() }
	if len(took) == 0 {
		fmt.Printf("%s: FAILED: %v\n", name, err)
		return
	}
	fmt.Printf("%-55s %2d hosts, %2d were away; back after: half %4.1f s, all %4.1f s", name, len(took), away, at(0.5), at(1))
	if err != nil {
		fmt.Print("  FAILED: ", err)
	}
	fmt.Println()
}
