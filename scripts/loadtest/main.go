// Command loadtest measures a server with a fleet of simulated agents and
// a year of data. `scripts/task perf` builds and runs it;
// docs/design/performance.md says what the numbers mean.
//
//	loadtest [flags] sqlite|postgres HOSTS
//	loadtest [flags] agent
//
// With -storms it measures the bad moments of an empty server with N hosts:
// all enrol, a restart, an outage. -longest makes a test of that.
//
// It is a development tool: no release has it.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

const (
	dbSQLite   = "sqlite"
	dbPostgres = "postgres"
	modeAgent  = "agent"
	modeBusy   = "agent-busy"
	yearDays   = 365
)

type config struct {
	database string
	hosts    int
	hang     int
	sooner   int
	server   string
	dir      string
	postgres string
	compare  string
	quiet    time.Duration
	work     time.Duration
	agent    string
	image    string
	prepare  bool
	more     bool
	// storms are the bad moments to measure, "" for none of them.
	storms     string
	everything bool
	spread     time.Duration
	patience   time.Duration
	// connections is how many the server opens to the database, 0 for its own choice.
	connections int
	// longest is what something simple may take during a storm, 0 for any time.
	longest time.Duration
}

func numCPU() int { return runtime.NumCPU() }

// size is what depends on the number of hosts: how many people work, how
// many days the data covers, and the targets of docs/design/performance.md.
type size struct {
	people, days       int
	page, search       [2]float64
	live, key          float64
	online             float64
	memoryMB, quietCPU float64
	databaseGB         float64
}

func sizeFor(hosts int) size {
	switch {
	case hosts <= 100:
		return size{3, yearDays, [2]float64{50, 150}, [2]float64{300, 1000}, 50, 30, 60, 256, 0.05, 1}
	case hosts <= 1000:
		return size{10, yearDays, [2]float64{100, 300}, [2]float64{1000, 2000}, 50, 30, 60, 1024, 0.25, 10}
	}
	return size{25, yearDays / 5, [2]float64{100, 300}, [2]float64{1000, 3000}, 100, 50, 120, 2048, 1, 50}
}

func main() {
	var c config
	flag.StringVar(&c.server, "server", "build/perf/platypus-server", "server binary to measure")
	flag.StringVar(&c.dir, "dir", "build/perf", "where data and results are kept")
	flag.StringVar(&c.postgres, "postgres", os.Getenv("PLATYPUS_PERF_POSTGRES_URL"), "PostgreSQL server; databases named perf_… are created on it")
	flag.StringVar(&c.compare, "compare", "", "JSON file of an earlier run to show beside this one")
	flag.DurationVar(&c.quiet, "quiet", time.Minute, "how long to measure with nobody working")
	flag.DurationVar(&c.work, "work", 90*time.Second, "how long people work")
	flag.StringVar(&c.agent, "agent", "build/perf/platypus-agent", "agent binary to measure, built without cgo")
	flag.StringVar(&c.image, "image", "postgres:17", "container image the agent runs in; any Linux")
	flag.IntVar(&c.hang, "hang", 0, "how many hosts connect but answer nothing the server asks; only the restart is measured")
	flag.IntVar(&c.sooner, "sooner", 0, "how many hosts have a suspicious login at once, and are collected sooner; only that is measured")
	flag.BoolVar(&c.more, "more", false, "measure large recordings and exports, and something new on every host with every alert rule on, in place of the work")
	flag.BoolVar(&c.prepare, "prepare", false, "only make the data")
	flag.StringVar(&c.storms, "storms", "", "measure bad moments on a new server, in place of all else: all, or some of "+strings.Join(stormNames, ","))
	flag.BoolVar(&c.everything, "everything", false, "storms: with what is off by default but costs something: relays, neighbours, vulnerabilities")
	flag.DurationVar(&c.spread, "spread", 3*time.Minute, "storms: within what time all hosts enrol")
	flag.DurationVar(&c.patience, "patience", 5*time.Minute, "storms: how long to wait for what does not end before its pace is all that is said")
	flag.IntVar(&c.connections, "connections", 0, "storms: how many connections to the database the server may open; 0 leaves it its default")
	flag.DurationVar(&c.longest, "longest", 0, "storms: fail when a sign-in, the host list, a terminal, a command or a tag takes longer; 0 only measures")
	flag.Parse()
	if err := c.parse(flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, c); err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		stop()
		os.Exit(1)
	}
}

// parse reads what to measure.
func (c *config) parse(args []string) error {
	if len(args) == 1 && slices.Contains([]string{modeAgent, modeBusy, modeTruth, modeRecord}, args[0]) {
		c.database = args[0]
		return nil
	}
	if len(args) != 2 || args[0] != dbSQLite && args[0] != dbPostgres {
		return errors.New("what to measure is missing: sqlite or postgres and a number of hosts, agent or agent-busy")
	}
	hosts, err := strconv.Atoi(args[1])
	if err != nil || hosts < 1 {
		return fmt.Errorf("%q is not a number of hosts", args[1])
	}
	for name, n := range map[string]int{"-hang": c.hang, "-sooner": c.sooner} {
		if n < 0 || n > hosts/2 {
			return fmt.Errorf("%s %d: at most half of the hosts", name, n)
		}
	}
	if args[0] == dbPostgres && c.postgres == "" {
		return errors.New("postgres needs -postgres or PLATYPUS_PERF_POSTGRES_URL")
	}
	c.database, c.hosts = args[0], hosts
	return nil
}

func run(ctx context.Context, c config) error {
	if err := os.Setenv("PLATYPUS_CA_KEK", masterKey); err != nil {
		return err
	}
	// The agents would log every call.
	log.SetLevel("error")
	var old *result
	if c.compare != "" {
		var err error
		if old, err = readResult(c.compare); err != nil {
			return err
		}
	}
	if c.database == modeRecord {
		return recordAgent(ctx)
	}
	if c.prepare {
		_, err := prepare(ctx, c)
		return err
	}
	name, measure := c.measurement()
	out := filepath.Join(c.dir, "results", name+"-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(out, 0o750); err != nil {
		return err
	}
	res := &result{Started: time.Now().UTC(), Commit: commit(), Database: c.database, Hosts: c.hosts, Machine: machine()}
	// What was too slow is shown as well.
	failed := measure(ctx, c, out, res)
	if err := failed; err != nil && !errors.Is(err, errTooLong) {
		return fmt.Errorf("%w (logs are in %s)", err, out)
	}
	if err := show(res, old, out); err != nil {
		return err
	}
	return failed
}

// measurement is what c asks for, and the name of its results.
func (c config) measurement() (string, func(context.Context, config, string, *result) error) {
	name := fmt.Sprintf("%s-%d", c.database, c.hosts)
	switch {
	case c.storms != "":
		return "storms-" + name, measureStorms
	case c.database == modeAgent || c.database == modeBusy:
		return c.database, measureAgent
	case c.database == modeTruth:
		return modeTruth, measureTruth
	}
	return name, measureServer
}

// show stores res in out, beside old, and prints it.
func show(res, old *result, out string) error {
	if err := res.save(filepath.Join(out, "result.json")); err != nil {
		return err
	}
	var table bytes.Buffer
	if err := res.write(&table, old); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "result.md"), table.Bytes(), 0o600); err != nil {
		return err
	}
	fmt.Printf("\n%s\nTable, JSON and profiles: %s\n", table.String(), out)
	return nil
}

// commit is what the working tree is at.
func commit() string {
	out, err := exec.Command("git", "describe", "--always", "--dirty", "--exclude=*").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// say tells whoever waits how far it is.
func say(format string, args ...any) {
	fmt.Printf("%s  %s\n", time.Now().Format(time.TimeOnly), fmt.Sprintf(format, args...))
}
