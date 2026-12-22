package usage

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// proc writes files as /proc has them.
func proc(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadPressure(t *testing.T) {
	dir := proc(t, map[string]string{
		"pressure/cpu":    "some avg10=0.18 avg60=0.03 avg300=0.11 total=58392201\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n",
		"pressure/memory": "some avg10=0.00 avg60=0.00 avg300=0.00 total=0\n",
		"pressure/io":     "some avg10=\n",
		"vmstat":          "nr_free_pages 1\noom_kill_disable 7\noom_kill 12\n",
	})
	want := [3]counters{{ok: true, a: 58.392201}, {ok: true}, {}}
	if got := readPressure(dir); got != want {
		t.Errorf("pressure = %+v", got)
	}
	if got := readKills(dir); got != (counters{ok: true, a: 12}) {
		t.Errorf("kills = %+v", got)
	}
	// A kernel without it, and other systems.
	if got := readPressure(t.TempDir()); got != [3]counters{} || readKills(t.TempDir()).ok {
		t.Errorf("without files: %+v", got)
	}
}

const id64 = "9d3a540648b07d2f3fbb87c53d099e7df36e9d5ca0417bd77af677ae24fc3016"

func TestServiceOf(t *testing.T) {
	docker := service{name: "9d3a540648b0", container: true}
	for raw, want := range map[string]service{
		"0::/system.slice/nginx.service\n":                                            {name: "nginx.service"},
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/backup.service\n": {name: "backup.service"},
		"0::/user.slice/user-1000.slice/session-3.scope\n":                            {name: "prog"},
		"0::/user.slice/user-1000.slice/user@1000.service/init.scope\n":               {name: "prog"},
		"0::/\n": {name: "prog"},
		"":       {name: "prog"},
		"0::/system.slice/docker-" + id64 + ".scope\n":                                     docker,
		"0::/system.slice/docker-" + id64 + ".scope/system.slice/x.service\n":              docker,
		"12:pids:/docker/" + id64 + "\n0::/system.slice/containerd.service\n":              docker,
		"4:memory:/system.slice/cron.service\n1:name=systemd:/system.slice/cron.service\n": {name: "cron.service"},
		"0::/kubepods.slice/kubepods-pod1.slice/cri-containerd-" + id64 + ".scope\n":       docker,
		"0::/system.slice/kubepods-pod1.slice:cri-containerd:" + id64 + "\n":               docker,
	} {
		if got := serviceOf(raw, "prog"); got != want {
			t.Errorf("%q: %+v, want %+v", raw, got, want)
		}
	}
}

// stat has name's processor time in ticks and its start.
func stat(name, user, system, started string) string {
	return "7 (" + name + ") S 1 1 1 0 -1 4194560 1 0 0 0 " + user + " " + system + " 0 0 20 0 1 0 " + started + " 1 1"
}

func TestTopServices(t *testing.T) {
	page := os.Getpagesize()
	files := map[string]string{
		"stat": "cpu  1000 0 0 9000 0 0 0 0 0 0\ncpu0 1\n", "meminfo": "MemTotal:       1000 kB\nMemFree: 1 kB\n",
		"10/stat": stat("a) S (b", "100", "50", "5"), "10/statm": "900 3 1 0 0 0 0", "10/cgroup": "0::/system.slice/web.service\n",
		"11/stat": stat("web", "0", "0", "6"), "11/statm": "900 1 1", "11/cgroup": "0::/system.slice/web.service\n",
		"12/stat": stat("gone", "500", "0", "7"), "13/stat": "broken", "self/stat": stat("self", "1", "1", "1"),
	}
	before := scanServices(proc(t, files))
	// 10 s of all processors later: 11 used 2 s, and 12 is another process
	// that used 1 s.
	files["stat"] = "cpu  1500 0 0 9500 0 0 0 0 0 0\n"
	files["11/stat"] = stat("web", "150", "50", "6")
	files["12/stat"] = stat("a) S (b", "100", "0", "99")
	got := top(before, scanServices(proc(t, files)))
	if len(got) != 2 || got[0].GetName() != "web.service" || got[0].GetCpuPercent() != 20 || got[1].GetName() != "a) S (b" || got[1].GetCpuPercent() != 10 {
		t.Fatalf("services = %v", got)
	}
	if want := float32(100 * float64(2*page) / (1000 * 1024)); math.Abs(float64(got[0].GetMemoryPercent()-want)) > 0.01 {
		t.Errorf("memory = %v, want %v", got[0].GetMemoryPercent(), want)
	}
	if top(nil, before) != nil {
		t.Error("services without a scan to compare with")
	}
}

func record(seq uint64, text string) logRecord {
	return logRecord{boot: "b", seq: seq, age: time.Minute, text: text}
}

func TestFindKills(t *testing.T) {
	summary := func(constraint, cgroup, task, pid string) string {
		return "oom-kill:constraint=" + constraint + ",nodemask=(null),cpuset=x,mems_allowed=0,oom_memcg=/docker/" + id64 +
			",task_memcg=" + cgroup + ",task=" + task + ",pid=" + pid + ",uid=0"
	}
	log := []logRecord{
		record(1, "usb 1-1: Product: secret of another program"),
		record(2, summary("CONSTRAINT_MEMCG", "/docker/"+id64, "perl", "8245")),
		record(3, "Memory cgroup out of memory: Killed process 8245 (perl) total-vm:215532kB, anon-rss:65024kB, file-rss:1776kB, shmem-rss:0kB, UID:0 pgtables:192kB oom_score_adj:0"),
		record(4, summary("CONSTRAINT_NONE", "/system.slice/db.service", "x,pid=1,uid=0", "9")),
		record(5, "Out of memory: Killed process 9 (x) total-vm:1) total-vm:4kB, anon-rss:1kB, file-rss:1kB, shmem-rss:2kB, UID:0"),
		// Linux 4.15 has no summary.
		record(6, "Killed process 77 (java) total-vm:8kB, anon-rss:4kB, file-rss:0kB"),
		record(7, "Out of memory and no killable processes..."),
	}
	got := findKills(log, 0)
	want := []*v2pb.OomKill{
		{Id: "b:3", Process: "perl", Pid: 8245, MemoryBytes: 66800 * 1024, Service: id64[:12], Container: true, ServiceLimit: true},
		{Id: "b:5", Process: "x) total-vm:1", Pid: 9, MemoryBytes: 4096, Service: "db.service"},
		{Id: "b:6", Process: "java", Pid: 77, MemoryBytes: 4096},
	}
	if len(got) != len(want) {
		t.Fatalf("kills = %v", got)
	}
	for i, w := range want {
		w.AgeMs = 60_000
		if got[i].String() != w.String() {
			t.Errorf("got  %v\nwant %v", got[i], w)
		}
	}
	if got := findKills(log, 4); len(got) != 2 {
		t.Errorf("from entry 4: %v", got)
	}
}

func TestParseLogRecord(t *testing.T) {
	seq, at, text, ok := parseLogRecord("3,1204,1838799994,-;Killed process 1\n SUBSYSTEM=x\n")
	if !ok || seq != 1204 || at != 1838799994*time.Microsecond || text != "Killed process 1" {
		t.Errorf("%d %s %q %v", seq, at, text, ok)
	}
	// 11 is an error of facility 1, a program that wrote to the log.
	for _, raw := range []string{"11,1,1,-;Killed process 1", "", "3,1;x", "x,1,1;x"} {
		if _, _, _, ok := parseLogRecord(raw); ok {
			t.Errorf("%q was taken", raw)
		}
	}
}

func TestOomWatch(t *testing.T) {
	kill := func(seq uint64) logRecord {
		return record(seq, "Out of memory: Killed process 5 (p) total-vm:1kB, anon-rss:1kB, file-rss:0kB")
	}
	log, failure, reads := []logRecord{kill(1)}, error(nil), 0
	read := func() ([]logRecord, error) { reads++; return log, failure }
	var o oomWatch
	step := func(what string, count float64, recall bool, want int) []*v2pb.OomKill {
		t.Helper()
		got := o.kills(counters{ok: true, a: count}, recall, read)
		if len(got) != want {
			t.Fatalf("%s: %v, want %d", what, got, want)
		}
		return got
	}
	step("before a server asked", 1, false, 0)
	if reads != 0 {
		t.Fatal("the log was read without need")
	}
	step("the first sample has what happened before", 1, true, 1)
	step("nothing new", 1, false, 0)
	log = append(log, kill(8))
	step("one more", 2, false, 1)
	step("another server", 2, true, 2)
	for i := range uint64(30) {
		log = append(log, kill(10+i))
	}
	if got := step("a flood", 32, false, maxKills); got[0].GetId() != "b:20" {
		t.Errorf("not the newest: %v", got[0])
	}

	failure = errors.New("operation not permitted")
	step("no log, nothing new", 32, true, 0)
	if got := step("no log", 35, false, 1); got[0].GetCount() != 3 || got[0].GetProcess() != "" || !strings.HasSuffix(got[0].GetId(), ":n35") {
		t.Errorf("without a log: %v", got[0])
	}
}

func TestMeterReportsPressureAndServices(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := testMeter()
		read, reads := m.read, 0.0
		var scans atomic.Int64
		m.read = func(ctx context.Context) reading {
			r := read(ctx)
			reads++
			// Memory waits 1 of 10 seconds, and from the second minute 5.
			waited := reads
			if reads > 7 {
				waited += 4 * (reads - 7)
			}
			r.pressure[pressureMemory] = counters{ok: true, a: waited}
			return r
		}
		m.services = func() *serviceScan {
			n := float64(scans.Add(1))
			return &serviceScan{cpu: 10 * n, processes: map[string]process{"1": {service: service{name: "db"}, cpu: n}}}
		}
		m.kernelLog = func() ([]logRecord, error) { return nil, errors.ErrUnsupported }
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go m.Run(ctx)
		o := make(pipes, 1)
		go func() { _ = m.Serve(ctx, o) }()
		server := <-o
		control(t, server, &v2pb.HostMetricsControl{IntervalSeconds: 60})
		s := receive(t, server)
		if p := s.GetMemoryPressure(); p.GetAvg() != 10 || p.GetMax() != 10 || s.CpuPressure != nil || s.Services != nil || scans.Load() != 0 {
			t.Fatalf("a quiet minute: %v, %d scans", s, scans.Load())
		}
		s = receive(t, server)
		if p := s.GetMemoryPressure(); p.GetAvg() != 50 || len(s.GetServices()) != 1 || s.GetServices()[0].GetCpuPercent() != 10 || scans.Load() != 2 {
			t.Fatalf("a busy minute: %v, %d scans", s, scans.Load())
		}
	})
}
