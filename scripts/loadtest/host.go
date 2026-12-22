package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// host is the number of a simulated host. Everything about it follows
// from the number, so the agents and the generator agree without storing
// anything, and two runs see the same fleet.
type host int

const (
	processesPerHost = 120
	historyPerHost   = 1500
	// exposedEvery: one host in so many has its SSH port on the internet.
	exposedEvery = 100
	// guessesPerDay is how often someone tries a password there.
	guessesPerDay = 500
	day           = 24 * time.Hour
)

func (h host) name() string { return fmt.Sprintf("%s-%05d", pick(h.rand("role"), roles), int(h)) }

func (h host) exposed() bool { return h%exposedEvery == 0 }

// rand returns a source for one thing about the host.
func (h host) rand(about string) *rand.Rand {
	sum := sha256.Sum256(fmt.Appendf(nil, "%d/%s", int(h), about))
	return rand.New(rand.NewChaCha8(sum)) //nolint:gosec // G404: repeatable test data, not a secret
}

func pick[T any](r *rand.Rand, from []T) T { return from[r.IntN(len(from))] }

func ptr[T any](v T) *T { return &v }

// token is n random hexadecimal digits: keys and ids do not compress, so
// neither may ours.
func token(r *rand.Rand, n int) string {
	b := make([]byte, (n+1)/2)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return hex.EncodeToString(b)[:n]
}

var (
	roles  = []string{"web", "db", "cache", "worker", "build", "proxy", "mail", "app"}
	admins = []string{"alice", "bob", "carol", "dave", "erin", "frank", "grace", "heidi"}
	// daemons are the user, the name and the command line of what runs on
	// a server. {n} is a number, {t} a token.
	daemons = [][3]string{
		{"root", "systemd", "/usr/lib/systemd/systemd --switched-root --system --deserialize {n}"},
		{"root", "sshd", "sshd: /usr/sbin/sshd -D [listener] 0 of 10-100 startups"},
		{"www-data", "nginx", "nginx: worker process {n}"},
		{"postgres", "postgres", "postgres: 17/main: app app 10.0.{n}.7(5{n}) idle"},
		{"app", "java", "/usr/lib/jvm/java-21/bin/java -Xmx{n}m -Dserver.id={t} -jar /srv/app/releases/{t}/app.jar"},
		{"app", "node", "node /srv/web/dist/server.js --port {n} --cluster {t}"},
		{"app", "python3", "/srv/worker/.venv/bin/python3 -m celery -A tasks worker -Q queue-{n} -n {t}"},
		{"redis", "redis-server", "/usr/bin/redis-server 127.0.0.1:{n}"},
		{"root", "containerd-shim", "/usr/bin/containerd-shim-runc-v2 -namespace moby -id {t}{t} -address /run/containerd/containerd.sock"},
		{"root", "kworker", "[kworker/{n}:1-events]"},
	}
	commands = []string{
		"ls -la /srv/app/releases/{t}", "cd /srv/app", "git pull --rebase origin release-{n}", "systemctl restart nginx",
		"systemctl status app-{n}", "journalctl -u app-{n} -n 200 --no-pager", "tail -f /var/log/nginx/access.log",
		"docker compose logs --tail {n} web", "docker exec -it {t} sh", "kubectl -n prod get pods -l release={t}",
		"psql -h db-{n}.internal -U app -c 'select count(*) from orders where batch = {n}'", "vim /etc/nginx/sites-enabled/app-{n}.conf",
		"curl -s http://127.0.0.1:{n}/healthz", "grep -r {t} /srv/app/config", "df -h", "htop", "sudo apt-get install -y htop",
		"rsync -av ./dist/ deploy@web-{n}.internal:/srv/web/{t}/", "tar czf /tmp/backup-{t}.tar.gz /srv/app/data", "exit",
	}
	envNames = []string{
		"PATH", "LANG", "HOME", "LOGNAME", "USER", "SHELL", "INVOCATION_ID", "JOURNAL_STREAM", "SYSTEMD_EXEC_PID", "DATABASE_URL",
		"REDIS_URL", "API_TOKEN", "RELEASE", "NODE_ENV", "JAVA_HOME", "OTEL_EXPORTER_OTLP_ENDPOINT",
	}
	envValues = map[string]string{
		"PATH": "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG": "C.UTF-8", "HOME": "/srv/app",
		"LOGNAME": "app", "USER": "app", "SHELL": "/bin/bash", "INVOCATION_ID": "{t}{t}", "JOURNAL_STREAM": "9:{n}",
		"SYSTEMD_EXEC_PID": "{n}", "DATABASE_URL": "postgres://app:{t}@db-{n}.internal:5432/app", "REDIS_URL": "redis://cache-{n}.internal:6379/0",
		"API_TOKEN": "tok_{t}{t}", "RELEASE": "{t}", "NODE_ENV": "production", "JAVA_HOME": "/usr/lib/jvm/java-21",
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://otel.internal:4317",
	}
)

// fill replaces {n} and {t}.
func fill(r *rand.Rand, s string) string {
	for strings.Contains(s, "{n}") {
		s = strings.Replace(s, "{n}", fmt.Sprint(r.IntN(9000)+1), 1)
	}
	for strings.Contains(s, "{t}") {
		s = strings.Replace(s, "{t}", token(r, 16), 1)
	}
	return s
}

func (h host) sysInfo() *v2pb.SysInfoResponse {
	r := h.rand("sysinfo")
	os := pick(r, [][2]string{{"ubuntu", "24.04"}, {"debian", "12"}, {"rocky", "9.4"}})
	memory := uint64(4<<r.IntN(5)) << 30
	cpus := uint32(2 << r.IntN(5))
	ip := fmt.Sprintf("10.%d.%d.%d", h>>16&255, h>>8&255, h&255)
	return &v2pb.SysInfoResponse{
		Os: "linux", Arch: "amd64", Hostname: h.name(), KernelVersion: "6.8.0-45-generic", MachineId: token(r, 32),
		Platform: os[0], PlatformFamily: "linux", PlatformVersion: os[1], Virtualization: "kvm", MachineType: "vm", Timezone: "UTC",
		NumCpu: cpus, NumCpuPhysical: cpus / 2, CpuModel: "Intel(R) Xeon(R) Platinum 8375C CPU @ 2.90GHz", CpuMhz: 2900,
		CpuPercent: r.Float64() * 60, MemTotal: memory, MemUsed: memory / 3, MemAvailable: memory / 2, MemFree: memory / 5,
		DiskTotal: 200 << 30, DiskUsed: uint64(r.IntN(200)) << 30, Load1: r.Float64() * 4, ProcessCount: processesPerHost,
		UptimeSeconds: 40 * 86400, BootTimeUnix: uint64(time.Now().Unix()) - 40*86400, CurrentUser: "root", PrimaryIp: ip,
		DefaultGateway: "10.0.0.1", Interfaces: []*v2pb.NetworkInterface{{Name: "eth0"}, {Name: "lo"}},
		BuildVersion: "loadtest", ProtocolVersion: link.ProtocolVersion, AgentSupport: plugin.AdvertisementProto(),
	}
}

func (h host) processes(top int) *v2pb.ProcessListResponse {
	r := h.rand("processes")
	out := &v2pb.ProcessListResponse{TotalCount: processesPerHost}
	if top == 0 {
		top = processesPerHost
	}
	for i := range min(top, processesPerHost) {
		d := pick(r, daemons)
		out.Processes = append(out.Processes, &v2pb.ProcessInfo{
			Pid: uint32(i*7 + 1), Ppid: 1, User: d[0], Name: d[1], Cmdline: fill(r, d[2]), Status: "S",
			CpuPercent: r.Float64() * 5, MemPercent: r.Float64() * 3, RssBytes: uint64(r.IntN(1 << 30)), NumThreads: 4,
			CreatedAtUnix: time.Now().Unix() - int64(r.IntN(3e6)),
		})
	}
	return out
}

// envProcesses are the processes with their environment. The last one is
// the shell of someone's current login, so two collections differ, as they
// do on a real host.
func (h host) envProcesses(now time.Time) []inventory.EnvProcess {
	r := h.rand("env")
	out := make([]inventory.EnvProcess, processesPerHost)
	for i := range out {
		d := pick(r, daemons)
		p := inventory.EnvProcess{
			PID: i*7 + 1, PPID: 1, User: d[0], Name: d[1], Executable: "/usr/bin/" + d[1], Cwd: "/",
			Cmdline: strings.Fields(fill(r, d[2])), StartedAtUnix: 1_760_000_000 + int64(r.IntN(1e6)), Environment: map[string]string{},
		}
		// Kernel threads have none.
		if d[1] != "kworker" {
			for _, name := range envNames[:8+r.IntN(len(envNames)-7)] {
				p.Environment[name] = fill(r, envValues[name])
			}
		}
		out[i] = p
	}
	last := &out[len(out)-1]
	last.PID, last.StartedAtUnix = 10_000+int(now.Unix()%20_000), now.Unix()
	return out
}

func (h host) envFiles() []inventory.EnvFile {
	r := h.rand("env files")
	out := []inventory.EnvFile{{Path: "/etc/environment", Kind: "system", Variables: map[string]string{"PATH": envValues["PATH"], "LANG": "C.UTF-8"}}}
	for i := range 9 {
		vars := map[string]string{}
		for range 12 {
			name := pick(r, envNames)
			vars[name] = fill(r, envValues[name])
		}
		out = append(out, inventory.EnvFile{Path: fmt.Sprintf("/srv/app-%d/.env", i), Kind: "dotenv", User: "app", Variables: vars})
	}
	return out
}

// history is one account's file after the other.
func (h host) history() []*storage.CommandHistoryEntry {
	r := h.rand("history")
	out := make([]*storage.CommandHistoryEntry, historyPerHost)
	const users = 3
	for i := range out {
		user := admins[(int(h)+i*users/len(out))%len(admins)]
		n := int64(i % (len(out) / users))
		out[i] = &storage.CommandHistoryEntry{
			Username: user, Shell: "bash", SourcePath: "/home/" + user + "/.bash_history", EntryIndex: n, LineNo: n + 1,
			Command: fill(r, pick(r, commands)),
		}
	}
	return out
}

// logins are the login events of one day (since 1970), in order: ten on an
// ordinary host. sshd and login each write their own log, so most appear
// twice, and the server pairs them.
func (h host) logins(dayNumber int64) []*storage.AuthEvent {
	r := h.rand(fmt.Sprint("logins ", dayNumber))
	start := dayNumber * int64(day/time.Second)
	var out []*storage.AuthEvent
	add := func(source, kind, user, ip string, at int64, more func(*storage.AuthEvent)) {
		e := &storage.AuthEvent{
			Source: source, Kind: kind, TsUs: at, User: user, RemoteIP: ip, PID: int64(r.IntN(30_000)),
			EventKey: fmt.Sprintf("%s:%s", source, token(r, 32)),
		}
		e.Service = "sshd"
		if more != nil {
			more(e)
		}
		out = append(out, e)
	}
	moment := func() int64 { return (start+int64(r.IntN(86_000)))*1_000_000 + int64(r.IntN(1e6)) }
	known := func(yes bool, success *bool) func(*storage.AuthEvent) {
		return func(e *storage.AuthEvent) { e.UserKnown, e.Success, e.Method = &yes, success, "password" }
	}
	for range 2 {
		at, user, ip := moment(), pick(r, admins), fmt.Sprintf("10.0.%d.%d", r.IntN(4), r.IntN(250)+1)
		add(storage.AuthSourceJournal, storage.AuthKindLogin, user, ip, at, func(e *storage.AuthEvent) {
			known(true, ptr(true))(e)
			e.Method, e.KeyType, e.KeyFingerprint = "publickey", "ED25519", sshKeyOf(user, 0)
		})
		add(storage.AuthSourceWtmp, storage.AuthKindLogin, user, ip, at+400_000, func(e *storage.AuthEvent) { known(true, ptr(true))(e); e.TTY = "pts/0" })
		add(storage.AuthSourceJournal, storage.AuthKindSudo, user, "", at+60_000_000, func(e *storage.AuthEvent) {
			known(true, ptr(true))(e)
			e.Service, e.TargetUser, e.Command, e.Cwd = "sudo", "root", fill(r, "/usr/bin/systemctl restart app-{n}"), "/home/"+user
		})
		add(storage.AuthSourceWtmp, "logout", user, "", at+600_000_000, func(e *storage.AuthEvent) { e.TTY = "pts/0" })
	}
	guesses := 1
	if h.exposed() {
		guesses = guessesPerDay
	}
	for range guesses {
		user := pick(r, []string{"root", "admin", "test", "oracle", "ubuntu", "user" + token(r, 3)})
		at, ip := moment(), fmt.Sprintf("%d.%d.%d.%d", 45+r.IntN(4), r.IntN(250), r.IntN(250), r.IntN(250)+1)
		add(storage.AuthSourceJournal, storage.AuthKindLoginFailed, user, ip, at, known(user == "root", ptr(false)))
		add(storage.AuthSourceBtmp, storage.AuthKindLoginFailed, user, ip, at+200_000, known(user == "root", ptr(false)))
	}
	sortByTime(out)
	return out
}

// sshKeyOf is the fingerprint of a person's nth key, the same on every
// host.
func sshKeyOf(user string, n int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s/%d", user, n))
	return "SHA256:" + hex.EncodeToString(sum[:])[:43]
}
