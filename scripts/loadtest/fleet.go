package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// identity is what a simulated agent keeps from its enrolment.
type identity struct {
	AgentID string `json:"agent_id"`
	Key     []byte `json:"key"`
	Cert    []byte `json:"cert"`
}

// trust is what an agent is installed with.
type trust struct {
	ServerKey string `json:"server_key"`
	TLSCA     string `json:"tls_ca_pem"`
}

// fleet is all simulated agents of a run, with the agent's own code for
// everything but the answers.
type fleet struct {
	addr       string
	key        []byte
	tls        *tls.Config
	plugins    []*v2pb.PluginInfo
	identities []identity
	// has is what each host has installed; one that was enrolled in this run
	// begins with nothing.
	has []*installed
	// relayed is the share of the hosts that reach the server through another
	// one, in percent. The bytes still go straight to it: only what the server
	// is told and stores is the same.
	relayed int
	traffic traffic
	// hang is how many of the hosts answer nothing.
	hang int
	// dress, if not nil, changes what answers on a link.
	dress func(h host, sess *link.Session, deps agent.AgentHandlerDeps) agent.AgentHandlerDeps
	// beside, if not nil, is what the agent itself sends on a link, in place of
	// the made-up usage.
	beside func(ctx context.Context, h host, sess *link.Session)

	online, collected atomic.Int64
	// upgraded are the agents that installed the new version, lists the lists
	// of hosts that agents were sent.
	upgraded, lists atomic.Int64
	// newer are the hosts whose agent was upgraded.
	newer sync.Map
	// seen are the hosts that were online before.
	seen sync.Map
	// dark is how many hosts, the first ones, have no line at the moment.
	dark atomic.Int64
	// lastError is of the last link that failed or ended.
	lastError atomic.Value

	mu sync.Mutex
	// up are the hosts that are online.
	up map[host]bool
	// upAfter is how long each agent took to connect the first time.
	upAfter []time.Duration
	stop    context.CancelFunc
	running sync.WaitGroup
}

func newFleet(addr string, t trust, identities []identity) (*fleet, error) {
	key, err := link.ParseServerKey(t.ServerKey)
	if err != nil {
		return nil, err
	}
	tlsConfig, err := agent.OuterTLSConfig([]byte(t.TLSCA))
	if err != nil {
		return nil, err
	}
	plugins, err := allPlugins()
	if err != nil {
		return nil, err
	}
	f := &fleet{addr: addr, key: key, tls: tlsConfig, plugins: plugins, identities: identities, up: map[host]bool{}}
	for range identities {
		f.has = append(f.has, &installed{all: plugins})
	}
	return f, nil
}

// client is one agent's own connection.
func (f *fleet) client(h host) *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: f.tls.Clone(), DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if f.isDark(h) {
			// Nobody answers.
			<-ctx.Done()
			return nil, ctx.Err()
		}
		c, err := f.traffic.dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &line{Conn: c, f: f, h: h}, nil
	}}}
}

func (f *fleet) isDark(h host) bool { return int64(h) < f.dark.Load() }

// cut takes the line away from the first n hosts, and gives it back to all
// others.
func (f *fleet) cut(n int) { f.dark.Store(int64(n)) }

// line is a connection that can lose all that is sent on it. Neither side is
// told; what is lost does not come again, so it is of no use after that.
type line struct {
	net.Conn
	f    *fleet
	h    host
	lost atomic.Bool
}

var errLost = errors.New("the line was down")

func (l *line) Read(b []byte) (int, error) {
	n, err := l.Conn.Read(b)
	if l.f.isDark(l.h) {
		l.lost.Store(true)
	}
	if !l.lost.Load() {
		return n, err
	}
	for err == nil && l.f.isDark(l.h) {
		_, err = l.Conn.Read(b)
	}
	return 0, errLost
}

func (l *line) Write(b []byte) (int, error) {
	if l.f.isDark(l.h) {
		l.lost.Store(true)
		return len(b), nil
	}
	if l.lost.Load() {
		return 0, errLost
	}
	return l.Conn.Write(b)
}

// connected are the agent ids of the hosts that are online and have a line.
func (f *fleet) connected() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.up))
	for i := range f.identities {
		if f.up[host(i)] && !f.isDark(host(i)) {
			out = append(out, f.identities[i].AgentID)
		}
	}
	return out
}

func (f *fleet) isUp(h host, up bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if up {
		f.up[h] = true
	} else {
		delete(f.up, h)
	}
}

// enrol gives the first n hosts an identity, a few at a time as an
// installer that goes over the fleet does.
func (f *fleet) enrol(ctx context.Context, n int, token string) error {
	f.identities, f.has = make([]identity, n), make([]*installed, n)
	return parallel(n, 16, func(i int) error { return f.enrolOne(ctx, host(i), token) })
}

func (f *fleet) enrolOne(ctx context.Context, h host, token string) error {
	info := h.sysInfo()
	res, err := agent.Enroll(ctx, agent.EnrollOptions{
		ServerURL: "https://" + f.addr, PAT: token, Hostname: h.name(), MachineID: info.GetMachineId(), HTTPClient: f.client(h), ServerKey: f.key,
		BuildVersion: info.GetBuildVersion(), ProtocolVersion: link.ProtocolVersion, SysInfo: info,
	})
	if err != nil {
		return fmt.Errorf("enrol host %d: %w", h, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.has[h] = &installed{all: f.plugins, only: map[string]bool{}, began: time.Now()}
	f.identities[h] = identity{AgentID: res.AgentID, Key: res.PrivateKey, Cert: res.Identity.CertPEM}
	return nil
}

// arrive has n new hosts enrol, evenly within spread, and stay connected until
// halt. One that cannot enrol tries again as the agent does.
func (f *fleet) arrive(n int, spread time.Duration, token string) {
	ctx, cancel := context.WithCancel(context.Background())
	f.stop = cancel
	f.identities, f.has = make([]identity, n), make([]*installed, n)
	begin := time.Now()
	for i := range n {
		f.running.Go(func() {
			h := host(i)
			if !pause(ctx, spread*time.Duration(i)/time.Duration(n)) {
				return
			}
			for wait := agent.NewBackoff(); ; {
				err := f.enrolOne(ctx, h, token)
				if err == nil {
					break
				}
				f.lastError.Store(err.Error())
				if !pause(ctx, wait.Next()) {
					return
				}
			}
			f.run(ctx, h, begin, false)
		})
	}
}

// start connects every agent, and keeps it connected until halt. Unless
// ahead is 0, no more than that many are connected, and each leaves when
// the server has collected from it: the quickest way to visit all.
func (f *fleet) start(ahead int) {
	ctx, cancel := context.WithCancel(context.Background())
	f.stop = cancel
	begin := time.Now()
	for i := range f.identities {
		f.running.Go(func() {
			for ahead > 0 && int64(i) >= f.collected.Load()+int64(ahead) {
				if !pause(ctx, 100*time.Millisecond) {
					return
				}
			}
			f.run(ctx, host(i), begin, ahead > 0)
		})
	}
}

// run keeps one agent connected until ctx ends or, when it is only
// visiting, the server has collected from it.
func (f *fleet) run(ctx context.Context, h host, begin time.Time, visiting bool) {
	ctx, leave := context.WithCancel(ctx)
	defer leave()
	up := sync.OnceFunc(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.upAfter = append(f.upAfter, time.Since(begin))
	})
	collected := sync.OnceFunc(func() {
		f.collected.Add(1)
		if visiting {
			// The answer is still on its way.
			time.AfterFunc(5*time.Second, leave)
		}
	})
	backoff := agent.NewBackoff()
	err := agent.ReconnectLoop(ctx, backoff,
		func() (time.Duration, error) { return f.connect(ctx, h, backoff, up, collected) },
		func(err error, _ time.Duration) { f.lastError.Store(err.Error()) })
	if err != nil && ctx.Err() == nil {
		f.lastError.Store(err.Error())
	}
}

func (f *fleet) halt() {
	f.stop()
	f.running.Wait()
}

// connect is one link of an agent, from the dial to its end.
// answers are what h does when the server asks.
func (f *fleet) answers(ctx context.Context, h host, sess *link.Session, collected func()) agent.AgentHandlerDeps {
	deps := h.handlers(f.has[h], collected)
	if f.hangs(h) {
		deps = hanging()
	}
	if f.dress != nil {
		deps = f.dress(h, sess, deps)
	}
	if deps.OnRelayHosts == nil {
		deps.OnRelayHosts = func(*v2pb.RelayHosts) { f.lists.Add(1) }
	}
	if deps.Upgrade == nil {
		deps.Upgrade = func(ctx context.Context, stream io.ReadWriteCloser, _ *v2pb.AgentUpgradeRequest) error {
			defer sess.Close() //nolint:errcheck // the new agent connects anew
			return f.upgrade(ctx, h, stream)
		}
	}
	sysInfo := deps.RPC.SysInfo
	if sysInfo != nil {
		deps.RPC.SysInfo = func(ctx context.Context, req *v2pb.SysInfoRequest) *v2pb.SysInfoResponse {
			info := sysInfo(ctx, req)
			if _, newer := f.newer.Load(h); newer && info != nil {
				info.BuildVersion = newVersion
			}
			return info
		}
	}
	deps.OnServerAddresses = func([]string) {}
	return deps
}

func (f *fleet) connect(ctx context.Context, h host, backoff *agent.Backoff, up, collected func()) (time.Duration, error) {
	id := f.identities[h]
	static, err := link.StaticKeyFromEd25519(ed25519.PrivateKey(id.Key))
	if err != nil {
		return 0, agent.Permanent(err)
	}
	block, _ := pem.Decode(id.Cert)
	if block == nil {
		return 0, agent.Permanent(errors.New("no certificate"))
	}
	dialCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	sess, err := link.Dial(dialCtx, link.DialOptions{
		URL: "wss://" + f.addr + "/api/v1/agent/link", HTTPClient: f.client(h), ServerKey: f.key, Static: static, Cert: block.Bytes,
		Addresses: true, Relay: func() *link.HelloRelay { return f.reach(h) },
	})
	if err != nil {
		return 0, err
	}
	f.online.Add(1)
	defer f.online.Add(-1)
	f.isUp(h, true)
	defer f.isUp(h, false)
	begin := time.Now()
	_, again := f.seen.LoadOrStore(h, true)
	up()
	deps := f.answers(ctx, h, sess, collected)
	deps.OnDrain = func(within time.Duration, _ string) { backoff.Drained(within) }
	linkCtx, ended := context.WithCancel(ctx)
	defer ended()
	switch {
	case f.hangs(h):
	case f.beside != nil:
		f.beside(linkCtx, h, sess)
	default:
		go h.sendLogs(linkCtx, sess, again)
		go func() {
			if err := h.sendUsage(linkCtx, sess); err != nil && linkCtx.Err() == nil {
				f.lastError.Store("usage: " + err.Error())
			}
		}()
	}
	err = agent.ServeLink(ctx, sess, deps)
	return time.Since(begin), err
}

// upgrade fetches what the agent does and says so. The agent that comes after
// it has the new version.
func (f *fleet) upgrade(ctx context.Context, h host, stream io.ReadWriteCloser) error {
	defer func() { _ = stream.Close() }()
	client := f.client(h)
	for _, path := range []string{"/v1/manifest/stable?os=linux&arch=amd64", "/v1/manifest/stable/signature?os=linux&arch=amd64", "/v1/artifacts/linux/amd64/" + newVersion} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+f.addr+path, nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			f.lastError.Store("upgrade: " + err.Error())
			return link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_FAILED, ErrorCode: "artifact_fetch_failed", ErrorMessage: err.Error()})
		}
		_, err = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK {
			f.lastError.Store(fmt.Sprintf("upgrade: %s: %s %v", path, res.Status, err))
			return link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_FAILED, ErrorCode: "artifact_fetch_failed", ErrorMessage: res.Status})
		}
		if err := link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_DOWNLOAD}); err != nil {
			return err
		}
	}
	f.newer.Store(h, true)
	f.upgraded.Add(1)
	return link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_EXITING})
}

// reach is what h says about its way to the server.
func (f *fleet) reach(h host) *link.HelloRelay {
	r := &link.HelloRelay{Addrs: []string{fmt.Sprintf("10.%d.%d.%d:7420", h>>16&255, h>>8&255, h&255)}, Why: link.LeftEnded}
	if int(h)%100 < f.relayed {
		// Through a host that has a way of its own.
		r.Next = f.identities[min(int(h)/100*100+f.relayed+int(h)%10, len(f.identities)-1)].AgentID
	}
	return r
}

// hangs reports whether h is one of the hosts that answer nothing. They are
// spread over the fleet.
func (f *fleet) hangs(h host) bool {
	return f.hang > 0 && int(h)%(len(f.identities)/f.hang) == 0 && int(h)/(len(f.identities)/f.hang) < f.hang
}

// settled waits until all agents have been online and the server has
// asked each for everything it collects on connect.
func (f *fleet) settled(ctx context.Context, progress func(online, collected int)) error {
	want := int64(len(f.identities) - f.hang)
	for tick := time.NewTicker(time.Second); ; {
		progress(int(f.online.Load()), int(f.collected.Load()))
		if f.collected.Load() >= want {
			tick.Stop()
			return nil
		}
		select {
		case <-ctx.Done():
			tick.Stop()
			return fmt.Errorf("%w: %d of %d agents online, %d collected, last error: %v", ctx.Err(), f.online.Load(), want, f.collected.Load(), f.lastError.Load())
		case <-tick.C:
		}
	}
}

// calm waits, for most at most, until the server asks the agents for next to
// nothing: what it collects after the first round would count as rest.
func (f *fleet) calm(ctx context.Context, most time.Duration) {
	const every = 5 * time.Second
	little := int64(200 * len(f.identities)) // at rest a third of it
	for begin, before := time.Now(), f.traffic.bytes.Load(); time.Since(begin) < most && pause(ctx, every); {
		now := f.traffic.bytes.Load()
		if now-before < little {
			return
		}
		before = now
	}
}

// onlineAfter is when the given share of the agents was online.
func (f *fleet) onlineAfter(share float64) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return quantile(slices.Clone(f.upAfter), share)
}

// traffic counts the bytes of connections, in both directions, as TCP
// carries them.
type traffic struct{ bytes atomic.Int64 }

func (t *traffic) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	return countedConn{c, t}, nil
}

type countedConn struct {
	net.Conn
	to *traffic
}

func (c countedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.to.bytes.Add(int64(n))
	return n, err
}

func (c countedConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.to.bytes.Add(int64(n))
	return n, err
}

// parallel runs do for 0 to n-1, at most width at once, and returns the
// errors.
func parallel(n, width int, do func(i int) error) error {
	errs := make([]error, n)
	free := make(chan struct{}, width)
	var wg sync.WaitGroup
	for i := range n {
		free <- struct{}{}
		wg.Go(func() {
			errs[i] = do(i)
			<-free
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}
