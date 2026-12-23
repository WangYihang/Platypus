package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Groups of requests, each with its own target.
const (
	groupPage     = "page"
	groupSearch   = "search"
	groupLive     = "live"
	groupTerminal = "terminal"
)

// request is one call the web UI makes. {p} stands for the project, {h}
// for a host.
type request struct{ name, group, path string }

// view is what is asked for when someone opens a page, all at once, and
// how often they open it.
type view struct {
	weight   int
	requests []request
}

func at(name, path string) request { return request{name, groupPage, "/api/v1/projects/{p}/" + path} }

func live(name, path string) request {
	return request{name, groupLive, "/api/v1/projects/{p}/hosts/{h}/" + path}
}

func search(name, path string) request {
	return request{name, groupSearch, "/api/v1/projects/{p}/inventory/" + path}
}

var views = []view{
	{3, []request{
		at("hosts summary", "hosts/summary"), at("findings summary", "security-findings/summary"), at("alerts summary", "alerts/summary"),
		at("upgrades summary", "agent_upgrades/summary"), at("plugin updates", "plugins/updates"), at("session stats", "sessions/stats"),
	}},
	{4, []request{at("host list", "hosts?limit=100"), at("host filters", "hosts/filters"), at("pending hosts", "hosts/pending"), at("pending count", "hosts/pending/count")}},
	{2, []request{at("host list, filtered", "hosts?limit=100&q=web&tag=env%3Dprod")}},
	{6, []request{at("host", "hosts/{h}"), at("host sessions", "hosts/{h}/sessions"), at("inventory status", "hosts/{h}/inventory/status"), live("system info", "sysinfo")}},
	{3, []request{live("processes", "processes")}},
	{1, []request{at("host history", "hosts/{h}/command-history?limit=200")}},
	{1, []request{at("host environment", "hosts/{h}/env")}},
	{2, []request{at("host logins", "hosts/{h}/auth-events"), at("host logins summary", "hosts/{h}/auth-events/summary")}},
	{2, []request{at("activity", "activities?limit=50")}},
	{2, []request{at("alerts", "alerts?limit=50"), at("alerts summary", "alerts/summary")}},
	{1, []request{at("recordings", "recordings?limit=50")}},
	{1, []request{at("tasks", "bulk_tasks?limit=50")}},
	{1, []request{search("history: common word", "command-history/search?q=nginx")}},
	{1, []request{search("history: no match", "command-history/search?q=no-such-command")}},
	{1, []request{search("environment: by name", "env/search?name=DATABASE_URL&exact=true")}},
	{1, []request{search("environment: no match", "env/search?value=no-such-value")}},
	{1, []request{search("logins: failed for root", "auth-events/search?user=root&success=false")}},
	{1, []request{search("logins: one address", "auth-events/search?remote=10.0.1.17")}},
	{1, []request{search("ssh keys: one key", "ssh-keys/search?fingerprint="+url.QueryEscape(sshKeyOf("alice", 0)))}},
}

// background is what an open tab asks for by itself, every 30 seconds.
var background = []request{at("pending count", "hosts/pending/count"), at("alerts summary", "alerts/summary")}

const (
	backgroundEvery = 30 * time.Second
	// thinking is the pause between two pages, on average.
	thinking = 4 * time.Second
	// keyEvery is how fast someone types.
	keyEvery = 200 * time.Millisecond
)

// latencies are the times of requests by name.
type latencies struct {
	mu     sync.Mutex
	times  map[string][]time.Duration
	groups map[string]string
	failed []string
}

func (l *latencies) add(name, group string, took time.Duration, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.failed = append(l.failed, err.Error())
		return
	}
	if l.times == nil {
		l.times, l.groups = map[string][]time.Duration{}, map[string]string{}
	}
	l.times[name] = append(l.times[name], took)
	l.groups[name] = group
}

// group is all times of a group.
func (l *latencies) group(group string) []time.Duration {
	var out []time.Duration
	for name, times := range l.times {
		if l.groups[name] == group {
			out = append(out, times...)
		}
	}
	return out
}

// quantile sorts times and returns the one that share of them do not
// exceed.
func quantile(times []time.Duration, share float64) time.Duration {
	if len(times) == 0 {
		return 0
	}
	slices.Sort(times)
	return times[min(int(share*float64(len(times))), len(times)-1)]
}

// crowd is the people at work.
type crowd struct {
	people  []*person
	project string
	hosts   []string
	agents  []string
	seen    latencies
}

func (c *crowd) work(ctx context.Context, length time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, length)
	defer cancel()
	var wg sync.WaitGroup
	for i, p := range c.people {
		r := rand.New(rand.NewPCG(uint64(i), 1)) //nolint:gosec // G404: repeatable load, not a secret
		terminal := c.agents[r.IntN(len(c.agents))]
		wg.Go(func() { c.browse(ctx, p, r) })
		wg.Go(func() { c.poll(ctx, p) })
		wg.Go(func() {
			if err := c.typeInTerminal(ctx, p, terminal); err != nil && ctx.Err() == nil {
				c.seen.add("", "", 0, fmt.Errorf("terminal: %w", err))
			}
		})
	}
	wg.Wait()
}

func (c *crowd) browse(ctx context.Context, p *person, r *rand.Rand) {
	var deck []view
	for _, v := range views {
		for range v.weight {
			deck = append(deck, v)
		}
	}
	for n := 0; pause(ctx, time.Duration(r.ExpFloat64()*float64(thinking))); n++ {
		// Every page comes up before one comes up again.
		if n%len(deck) == 0 {
			r.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
		}
		c.open(ctx, p, deck[n%len(deck)].requests, c.pickHost(r))
	}
}

const (
	// aloneTimes is how often each request is repeated alone, unless that
	// takes longer than aloneMost.
	aloneTimes = 20
	aloneMost  = 5 * time.Second
)

// alone makes every request by itself, one after the other.
func (c *crowd) alone(ctx context.Context) *latencies {
	quiet := &crowd{people: c.people, project: c.project, hosts: c.hosts}
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: repeatable load, not a secret
	done := map[string]bool{}
	for _, v := range views {
		for _, q := range v.requests {
			if done[q.name] {
				continue
			}
			done[q.name] = true
			begin := time.Now()
			for n := 0; n < aloneTimes && time.Since(begin) < aloneMost; n++ {
				quiet.open(ctx, c.people[n%len(c.people)], []request{q}, c.pickHost(r))
			}
		}
	}
	return &quiet.seen
}

// pickHost takes a host under attack more often than there are: people
// look at those.
func (c *crowd) pickHost(r *rand.Rand) string {
	i := r.IntN(len(c.hosts))
	if r.IntN(10) == 0 {
		i -= i % exposedEvery
	}
	return c.hosts[i]
}

func (c *crowd) poll(ctx context.Context, p *person) {
	for pause(ctx, backgroundEvery) {
		c.open(ctx, p, background, "")
	}
}

func (c *crowd) open(ctx context.Context, p *person, requests []request, h string) {
	var wg sync.WaitGroup
	for _, q := range requests {
		wg.Go(func() {
			begin := time.Now()
			err := p.do(ctx, http.MethodGet, expand(q.path, c.project, h), nil, nil)
			if ctx.Err() == nil {
				c.seen.add(q.name, q.group, time.Since(begin), err)
			}
		})
	}
	wg.Wait()
}

func expand(path, project, h string) string {
	return string(bytes.ReplaceAll(bytes.ReplaceAll([]byte(path), []byte("{p}"), []byte(project)), []byte("{h}"), []byte(h)))
}

// pause waits, and says whether ctx still runs.
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// typeInTerminal opens a terminal as the web UI does and times how long
// each key takes to come back.
func (c *crowd) typeInTerminal(ctx context.Context, p *person, agentID string) error {
	begin := time.Now()
	ws, _, err := websocket.Dial(ctx, fmt.Sprintf("wss://%s/api/v1/projects/%s/agents/%s/terminal/ws", serverAddr, c.project, agentID),
		&websocket.DialOptions{HTTPClient: p.http, Subprotocols: []string{"tty", "Bearer." + p.token}})
	if err != nil {
		return err
	}
	defer func() { _ = ws.CloseNow() }()
	if err := ws.Write(ctx, websocket.MessageBinary, []byte(`1{"columns":180,"rows":45}`)); err != nil {
		return err
	}
	if _, frame, err := ws.Read(ctx); err != nil || len(frame) == 0 || frame[0] != '4' {
		return errors.Join(errors.New("no shell"), err)
	}
	c.seen.add("terminal: open", groupLive, time.Since(begin), nil)
	for pause(ctx, keyEvery) {
		begin := time.Now()
		if err := ws.Write(ctx, websocket.MessageBinary, []byte("0x")); err != nil {
			return err
		}
		if _, _, err := ws.Read(ctx); err != nil {
			return err
		}
		c.seen.add("terminal: key", groupTerminal, time.Since(begin), nil)
	}
	return ws.Close(websocket.StatusNormalClosure, "")
}

// bulkMost is how many hosts the server takes in one bulk command.
const bulkMost = 500

// bulk runs a command on every host, and returns how long it took until
// all had answered.
func (c *crowd) bulk(ctx context.Context) (time.Duration, error) {
	begin := time.Now()
	for agents := range slices.Chunk(c.agents, bulkMost) {
		var answer struct {
			Results []struct {
				Error string `json:"error"`
			} `json:"results"`
		}
		if err := c.people[0].do(ctx, http.MethodPost, "/api/v1/projects/"+c.project+"/agents/bulk/exec",
			map[string]any{"agent_ids": agents, "command": "uptime"}, &answer); err != nil {
			return 0, err
		}
		for _, r := range answer.Results {
			if r.Error != "" {
				return 0, fmt.Errorf("bulk command: %s", r.Error)
			}
		}
	}
	return time.Since(begin), nil
}

// typeDuringBulk has everyone type in a terminal while bulk commands run
// on all hosts. It returns the times of the commands and of the keys, and
// what failed.
func (c *crowd) typeDuringBulk(ctx context.Context, length time.Duration) (commands, keys []time.Duration, failed []string) {
	typing := &crowd{people: c.people, project: c.project}
	keysCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for i, p := range c.people {
		wg.Go(func() {
			if err := typing.typeInTerminal(keysCtx, p, c.agents[i%len(c.agents)]); err != nil && keysCtx.Err() == nil {
				typing.seen.add("", "", 0, fmt.Errorf("terminal: %w", err))
			}
		})
	}
	for begin := time.Now(); time.Since(begin) < length && ctx.Err() == nil; {
		took, err := c.bulk(ctx)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		commands = append(commands, took)
		pause(ctx, 200*time.Millisecond) // the server allows a person 10 a second
	}
	stop()
	wg.Wait()
	return commands, typing.seen.group(groupTerminal), append(failed, typing.seen.failed...)
}
