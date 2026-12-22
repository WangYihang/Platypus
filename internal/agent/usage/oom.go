package usage

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// maxKills is how many kills one sample reports, the newest ones.
const maxKills = 20

// logRecord is an entry of the kernel's log.
type logRecord struct {
	// boot names the start of the host that seq counts from.
	boot string
	seq  uint64
	age  time.Duration
	text string
}

// oomWatch finds the processes the kernel ended for lack of memory.
type oomWatch struct {
	count counters
	// next is the first entry of the log not looked at yet.
	next uint64
}

// kills returns those since the last call, or with recall all that the
// log still has. The log is read only when count rose. It holds text of
// other programs too: only the fields of an out-of-memory record are used,
// and nothing else of it leaves the host.
func (o *oomWatch) kills(count counters, recall bool, readLog func() ([]logRecord, error)) []*v2pb.OomKill {
	rose := 0.0
	if o.count.ok && count.ok {
		rose = count.a - o.count.a
	}
	o.count = count
	if recall {
		o.next = 0
	}
	if rose <= 0 && !recall {
		return nil
	}
	log, err := readLog()
	if err != nil {
		if rose <= 0 {
			return nil
		}
		// The log is for root, and a container has none.
		id := bootID(procDir) + ":n" + strconv.FormatFloat(count.a, 'f', 0, 64)
		return []*v2pb.OomKill{{Id: id, Count: uint32(min(rose, math.MaxUint32))}}
	}
	found := findKills(log, o.next)
	if len(log) > 0 {
		o.next = log[len(log)-1].seq + 1
	}
	return found[max(len(found)-maxKills, 0):]
}

var (
	// The summary of a kill, since Linux 4.19. The name of a program may
	// hold anything.
	oomSummary = regexp.MustCompile(`^oom-kill:constraint=(\w+),.*?,task_memcg=(.*?),task=.*,pid=(\d+),uid=\d+$`)
	oomKilled  = regexp.MustCompile(`^(Memory cgroup )?(?:[Oo]ut of memory[^:]*: )?Killed process (\d+) \((.*)\),? .*?total-vm:\d+kB, anon-rss:(\d+)kB, file-rss:(\d+)kB(?:, shmem-rss:(\d+)kB)?`)
)

// findKills returns the kills in the log from entry next on.
func findKills(log []logRecord, next uint64) []*v2pb.OomKill {
	var out []*v2pb.OomKill
	summaries := map[string][]string{} // by PID
	for _, r := range log {
		if m := oomSummary.FindStringSubmatch(r.text); m != nil {
			summaries[m[3]] = m
			continue
		}
		m := oomKilled.FindStringSubmatch(r.text)
		if m == nil || r.seq < next {
			continue
		}
		pid, _ := strconv.ParseUint(m[2], 10, 32)
		k := &v2pb.OomKill{
			Id: r.boot + ":" + strconv.FormatUint(r.seq, 10), AgeMs: uint64(max(r.age, 0).Milliseconds()), //nolint:gosec // G115: not negative
			Process: m[3], Pid: uint32(pid), ServiceLimit: m[1] != "",
		}
		for _, kb := range m[4:] {
			n, _ := strconv.ParseUint(kb, 10, 53)
			k.MemoryBytes += n * 1024
		}
		if s := summaries[m[2]]; s != nil {
			in := serviceIn(s[2])
			k.Service, k.Container = in.name, in.container
			k.ServiceLimit = k.ServiceLimit || s[1] == "CONSTRAINT_MEMCG"
			delete(summaries, m[2])
		}
		out = append(out, k)
	}
	return out
}

// parseLogRecord reads "<priority>,<seq>,<microseconds>,<flags>;<text>",
// with further lines of details. A program can write to the log, but not
// as the kernel, which is facility 0: ok is false for its entries.
func parseLogRecord(raw string) (seq uint64, at time.Duration, text string, ok bool) {
	head, text, found := strings.Cut(raw, ";")
	f := strings.Split(head, ",")
	if !found || len(f) < 3 {
		return 0, 0, "", false
	}
	priority, err1 := strconv.ParseUint(f[0], 10, 32)
	seq, err2 := strconv.ParseUint(f[1], 10, 64)
	us, err3 := strconv.ParseInt(f[2], 10, 64)
	text, _, _ = strings.Cut(text, "\n")
	return seq, time.Duration(us) * time.Microsecond, text, err1 == nil && err2 == nil && err3 == nil && priority>>3 == 0
}
