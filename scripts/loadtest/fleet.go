package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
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
	traffic    traffic
	// hang is how many of the hosts answer nothing.
	hang int

	online, collected atomic.Int64
	// lastError is of the last link that failed or ended.
	lastError atomic.Value

	mu sync.Mutex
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
	plugins, err := installedPlugins()
	if err != nil {
		return nil, err
	}
	return &fleet{addr: addr, key: key, tls: tlsConfig, plugins: plugins, identities: identities}, nil
}

// client is one agent's own connection.
func (f *fleet) client() *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: f.tls.Clone(), DialContext: f.traffic.dial, DisableKeepAlives: true}}
}

// enrol gives the first n hosts an identity, a few at a time as an
// installer that goes over the fleet does.
func (f *fleet) enrol(ctx context.Context, n int, token string) error {
	f.identities = make([]identity, n)
	return parallel(n, 16, func(i int) error {
		h := host(i)
		info := h.sysInfo()
		res, err := agent.Enroll(ctx, agent.EnrollOptions{
			ServerURL: "https://" + f.addr, PAT: token, Hostname: h.name(), MachineID: info.GetMachineId(), HTTPClient: f.client(), ServerKey: f.key,
			BuildVersion: info.GetBuildVersion(), ProtocolVersion: link.ProtocolVersion, SysInfo: info,
		})
		if err != nil {
			return fmt.Errorf("enrol host %d: %w", i, err)
		}
		f.identities[i] = identity{AgentID: res.AgentID, Key: res.PrivateKey, Cert: res.Identity.CertPEM}
		return nil
	})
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
		URL: "wss://" + f.addr + "/api/v1/agent/link", HTTPClient: f.client(), ServerKey: f.key, Static: static, Cert: block.Bytes,
	})
	if err != nil {
		return 0, err
	}
	f.online.Add(1)
	defer f.online.Add(-1)
	begin := time.Now()
	up()
	deps := h.handlers(f.plugins, collected)
	if f.hangs(h) {
		deps = hanging()
	}
	deps.OnDrain = func(within time.Duration, _ string) { backoff.Drained(within) }
	linkCtx, ended := context.WithCancel(ctx)
	defer ended()
	if !f.hangs(h) {
		go func() {
			if err := h.sendUsage(linkCtx, sess); err != nil && linkCtx.Err() == nil {
				f.lastError.Store("usage: " + err.Error())
			}
		}()
	}
	err = agent.ServeLink(ctx, sess, deps)
	return time.Since(begin), err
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
