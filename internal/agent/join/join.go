// Package join lets a new host into a project with a join key, through the
// server or a host in its network, and goes on until that works. See
// docs/design/join-key.md.
package join

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/joinkey"
	"github.com/WangYihang/Platypus/internal/relay"
)

const (
	pauseFirst = 2 * time.Second // doubles with each round
	pauseMost  = 5 * time.Minute
	enrollTime = 40 * time.Second // more than a host takes at most
	dialTime   = 5 * time.Second
	// The server answers the same request again for 10 minutes. After less than
	// that a new one is made.
	sameRequest = 8 * time.Minute
)

// Options of a new host.
type Options struct {
	Key *joinkey.Key
	// Enroll is as for an install token, but the token and the server's key and
	// address are those of Key.
	Enroll agent.BootstrapV2Options
	Server string // host:port, in place of the key's; "" is that
	// Keep writes down, before the identity counts, where the server is and the
	// host that this one came through, "" for none.
	Keep func(server, through string) error
	Log  *slog.Logger

	// In tests these replace the network, the search and the waiting.
	Dial  func(ctx context.Context, addr string) (net.Conn, error)
	Look  func(ctx context.Context, door []byte) ([]string, error)
	Pause func(ctx context.Context, d time.Duration)
}

type joiner struct {
	Options
	door    []byte
	request agent.EnrollOptions
	made    time.Time // of the key in request
	given   string    // Options.Server
}

// Run returns when this host has an identity, or ctx ends.
func Run(ctx context.Context, o Options) error {
	given := o.Server
	o.defaults()
	o.Enroll.PAT, o.Enroll.ServerKey = o.Key.Token, o.Key.ServerKey
	request, err := agent.EnrollOptionsOf(ctx, o.Enroll)
	if err != nil {
		return err
	}
	j := &joiner{Options: o, door: o.Key.Door(), request: request, given: given}
	for wait, round := pauseFirst, 1; ; wait, round = min(2*wait, pauseMost), round+1 {
		tried := j.round(ctx)
		if tried == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		d := wait/2 + rand.N(wait/2) //nolint:gosec // G404: many hosts may start together
		o.Log.Warn("this host has not joined yet; it tries again",
			slog.Any("tried", tried.said), slog.String("check", tried.check()), slog.Int("round", round), slog.Duration("next_try_in", d.Round(time.Second)))
		o.Pause(ctx, d)
	}
}

func (o *Options) defaults() {
	if o.Server == "" {
		o.Server = o.Key.Server
	}
	if o.Dial == nil {
		o.Dial = func(ctx context.Context, addr string) (net.Conn, error) {
			return (&net.Dialer{Timeout: dialTime}).DialContext(ctx, "tcp", addr)
		}
	}
	if o.Look == nil {
		o.Look = relay.Look
	}
	if o.Pause == nil {
		o.Pause = func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		}
	}
}

// attempts of a round, for whoever reads the log.
type attempts struct {
	said    []string
	refused bool // the server said no
	host    bool // a host of the project answered
}

func (a *attempts) add(where string, err error) {
	text := err.Error()
	if no, ok := errors.AsType[*agent.EnrollRefused](err); ok {
		a.refused = a.refused || no.Status < http.StatusInternalServerError && no.Status != http.StatusTooManyRequests
		text = no.Text
		if text == "" {
			text = "status " + http.StatusText(no.Status)
		}
	}
	a.said = append(a.said, where+": "+text)
}

// check is what to look at. That nobody answers can have more than one cause,
// as hosts say nothing to a key that is no longer good.
func (a *attempts) check() string {
	switch {
	case a.refused:
		return "the join key, in the web UI under Add hosts"
	case a.host:
		return "whether the hosts above are online in the web UI"
	}
	return "in the web UI, whether the join key is still good, and hosts of the project may carry others; " +
		"on the network, whether an online host is in the same network segment, multicast to UDP port 7420 and its answer pass this host's firewall, " +
		"and TCP port 7420 of the host is open. Where multicast does not pass, as in most clouds, make a key with the addresses of hosts or the server's"
}

// round tries everything once. nil: this host has joined.
func (j *joiner) round(ctx context.Context) *attempts {
	tried := &attempts{}
	if j.Server != "" {
		err := j.direct(ctx)
		if err == nil {
			return nil
		}
		tried.add("server "+j.Server, err)
	}
	found, err := j.Look(ctx, j.door)
	switch {
	case ctx.Err() != nil:
		return tried
	case err != nil:
		tried.add("search in the network", err)
	case len(found) == 0:
		tried.said = append(tried.said, "search in the network: no host answered")
	}
	for _, addr := range slices.Concat(found, j.fixed(found)) {
		if ctx.Err() != nil {
			break
		}
		err := j.through(ctx, addr, tried)
		if err == nil {
			return nil
		}
		tried.add("host "+addr, err)
	}
	return tried
}

// fixed are the addresses in the key but not in found, in any order.
func (j *joiner) fixed(found []string) []string {
	addrs := slices.DeleteFunc(slices.Clone(j.Key.Addrs), func(a string) bool { return slices.Contains(found, a) })
	rand.Shuffle(len(addrs), func(i, k int) { addrs[i], addrs[k] = addrs[k], addrs[i] }) //nolint:gosec // G404: spreads load
	return addrs
}

// direct enrolls at the server. The certificate outside is not checked, as the
// key has no CA: the request is sealed to the server's own key, and only that
// can answer it.
func (j *joiner) direct(ctx context.Context) error {
	client := &http.Client{Transport: &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		DialContext:     func(ctx context.Context, _, addr string) (net.Conn, error) { return j.Dial(ctx, addr) },
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, NextProtos: []string{agent.ALPNAgent}}, //nolint:gosec // G402: see above
	}}
	defer client.CloseIdleConnections()
	return j.enroll(ctx, j.Server, "", func(ctx context.Context, sealed []byte) (int, []byte, error) {
		return agent.PostEnroll(ctx, client, "https://"+j.Server, sealed)
	})
}

// through enrolls by the host at addr.
func (j *joiner) through(ctx context.Context, addr string, tried *attempts) error {
	host, err := relay.Open(ctx, addr, j.door, j.Dial)
	if err != nil {
		return err
	}
	defer func() { _ = host.Close() }()
	tried.host = true
	return j.enroll(ctx, host.Server, addr, host.Send)
}

func (j *joiner) enroll(ctx context.Context, server, through string, send func(context.Context, []byte) (int, []byte, error)) error {
	name, _, err := net.SplitHostPort(server)
	if err != nil {
		return err
	}
	if err := j.freshKey(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, enrollTime)
	defer cancel()
	j.request.ServerHost, j.request.Send = name, send
	res, err := agent.Enroll(ctx, j.request)
	if err != nil {
		return err
	}
	return j.keep(res, server, through)
}

// freshKey makes the private key of this host, or keeps the one that a request
// was sent with: its answer may have been lost.
func (j *joiner) freshKey() error {
	if j.request.CSR != nil && time.Since(j.made) < sameRequest {
		return nil
	}
	var err error
	var key ed25519.PrivateKey
	if j.request.CSR, key, err = agent.GenerateCSR(); err != nil {
		return err
	}
	j.request.PrivateKey, j.made = key, time.Now()
	return nil
}

func (j *joiner) keep(res *agent.EnrollResult, server, through string) error {
	server = cmp.Or(j.given, res.ServerEndpoint, server)
	if err := j.Keep(server, through); err != nil {
		return err
	}
	if len(j.Enroll.TLSCAPEM) == 0 {
		j.Enroll.TLSCAPEM = res.TLSCAPEM
	}
	if _, err := agent.PersistEnrollment(j.Enroll, res); err != nil {
		return err
	}
	j.Log.Info("this host has joined", slog.String("agent_id", res.AgentID), slog.String("server", server), slog.String("through", through))
	return nil
}
