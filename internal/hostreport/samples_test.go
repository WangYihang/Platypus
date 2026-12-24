package hostreport

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

func reported[T any](order string, total int, rows ...T) operations.ReportList[T] {
	return operations.ReportList[T]{Items: rows, Total: max(total, len(rows)), Order: order}
}

// TestSamples renders the reports that are hard to come by: of a busy
// host, with lists cut at their limits, of a host with half of its data
// missing, and of a hostile one. To look at them:
//
//	REPORT_SAMPLES=/some/dir go test ./internal/hostreport -run TestSamples
func TestSamples(t *testing.T) {
	dir := os.Getenv("REPORT_SAMPLES")
	if dir == "" {
		dir = t.TempDir()
	}
	now := int64(1798106400)
	save := func(name string, r *operations.HostReport) {
		if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(render(t, r)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	host := operations.ReportHost{ID: "3f6c2a9e-7f0b-4d7e-9f61-0d5f7b1c2a11", Hostname: "web-fra-01", Project: "Shop", Online: true,
		MachineID: "9b1f7c0e2d5a4c3b8e6f", LastSeenAtUnix: now, FirstSeenAtUnix: now - 90*86400, BootTimeUnix: now - 21*86400,
		Tags:  []operations.HostTagView{{Key: "env", Value: "prod"}, {Key: "role", Value: "web"}, {Key: "pinned"}},
		Note:  "Front end of the shop.\nDrain it at the load balancer before a restart.",
		Facts: []operations.HostFact{{Name: "Addresses", Value: "10.20.0.11, fe80::5054:ff:fe12:3456"}, {Name: "Egress IP", Value: "203.0.113.24"}, {Name: "Operating system", Value: "linux"}, {Name: "Platform", Value: "ubuntu 24.04"}, {Name: "Kernel", Value: "6.8.0-51-generic"}, {Name: "Architecture", Value: "amd64"}, {Name: "CPU", Value: "8 x AMD EPYC 7763"}, {Name: "Memory", Value: "32 GiB"}, {Name: "Agent version", Value: "2.4.0"}}}
	var secs []operations.ReportSection
	titles := []string{"Security findings", "Alerts", "Secrets in configuration files", "SSH", "Logins", "Autostart", "Containers", "Environment variables", "Command history", "Processes", "Listening ports", "Services", "Packages"}
	for i, s := range sections {
		secs = append(secs, operations.ReportSection{Section: s, Title: titles[i], State: "included", CollectedAtUnix: now - int64(i+1)*2400})
	}
	uid, yes := uint32(1000), true
	r := &operations.HostReport{SchemaVersion: 1, GeneratedAtUnix: now, GeneratedBy: "alice", Host: host, Sections: secs}
	r.Findings = &operations.ReportFindings{Counts: storage.SeverityCounts{Critical: 1, High: 1, Medium: 1}, ReportList: reported("the most severe first", 0,
		operations.ReportFinding{Severity: "critical", CheckID: "ssh.root_password", Title: "Root can log in with a password", Description: "sshd accepts a password for root, which is what most attacks on SSH try.", Evidence: "/etc/ssh/sshd_config:34  PermitRootLogin yes", Remediation: "Set PermitRootLogin to prohibit-password and reload sshd."},
		operations.ReportFinding{Severity: "high", CheckID: "auth.sudoers", Title: "Sudo without a password", Description: "The user deploy can run commands as root without a password.", Evidence: "/etc/sudoers.d/deploy:1", Remediation: "Limit the rule to the commands that are needed."},
		operations.ReportFinding{Severity: "medium", CheckID: "kernel.sysctl", Title: "Unprivileged BPF is allowed", Description: "Any user can load BPF programs.", Evidence: "kernel.unprivileged_bpf_disabled = 0", Remediation: "Set it to 1."})}
	al := reported("the last seen first", 0, operations.AlertView{Severity: "high", Title: "New SSH key for root", Detail: "ED25519 SHA256:pX9d…, comment laptop-old", State: "open", Count: 1, OpenedAtMs: (now - 7200) * 1000, LastSeenAtMs: (now - 7200) * 1000},
		operations.AlertView{Severity: "medium", Title: "Login after 214 failed ones from 198.51.100.7", State: "acknowledged", AcknowledgedByName: "bob", Count: 3, OpenedAtMs: (now - 86400) * 1000, LastSeenAtMs: (now - 50000) * 1000})
	r.Alerts = &al
	cf := reported("the riskiest first", 0, operations.ReportLeak{Risk: "high", Category: "env", Title: "API token", Location: "/srv/shop/.env:3", Remediation: "Move it to the secret store and make a new one."})
	r.Config = &cf
	r.SSH = &operations.ReportSSH{Installed: &yes, Version: "OpenSSH_9.6p1 Ubuntu-3ubuntu13.5",
		Accounts: reported("by name", 0, operations.ReportSSHAccount{User: "deploy", UID: &uid, Shell: "/bin/bash", AuthorizedKeys: 2}, operations.ReportSSHAccount{User: "root", Shell: "/bin/bash", AuthorizedKeys: 1, PrivateKeys: 1}),
		Keys:     reported("by kind, user and file", 0, operations.SSHKeyView{Kind: "authorized", User: "deploy", Path: "/home/deploy/.ssh/authorized_keys", Line: 1, KeyType: "ssh-ed25519", Bits: 256, Fingerprint: "SHA256:pX9dQ0m3v7Yk2f1s8Zb6Wn4LrTqE5uJcHaGiKoMxNyU", Comment: "alice@laptop", LastLogin: &operations.SSHKeyLastLogin{HostUs: (now - 9000) * 1e6}}, operations.SSHKeyView{Kind: "host", Path: "/etc/ssh/ssh_host_ed25519_key.pub", KeyType: "ssh-ed25519", Bits: 256, Fingerprint: "SHA256:aB3dQ0m3v7Yk2f1s8Zb6Wn4LrTqE5uJcHaGiKoMxNyU"}),
		Settings: reported("by name", 0, operations.ReportSSHSetting{Keyword: "passwordauthentication", Value: "yes"}, operations.ReportSSHSetting{Keyword: "permitrootlogin", Value: "yes"})}
	from := now - 25*86400
	r.Logins = &operations.AuthEventsSummary{}
	fill(reflect.ValueOf(r.Logins).Elem(), "x")
	r.Logins.SinceUnix, r.Logins.SessionsAtUnix, r.Logins.Coverage.CompleteFromUnix = now-30*86400, now-9600, &from
	r.Logins.Counts = map[string]int64{"login": 214, "login_failed": 18342, "sudo": 77}
	r.Logins.SessionsTruncated, r.Logins.LastLoginsTruncated, r.Logins.HiddenNameFailures = false, false, 12
	as := reported("by kind and name", 0, operations.ReportEntry{Kind: "cron", Name: "backup", Path: "/etc/cron.d/backup", Line: 2, User: "root", Trigger: "schedule", Schedule: "17 3 * * *", Enabled: true}, operations.ReportEntry{Kind: "systemd", Name: "shop.service", Path: "/etc/systemd/system/shop.service", User: "deploy", Trigger: "boot", Enabled: true, Flags: []string{"not_from_package"}})
	r.Autostart = &as
	r.Containers = &operations.ReportContainers{Images: 6, ReportList: reported("running ones first, then by name", 0,
		operations.ReportContainer{Runtime: "docker", Name: "shop-web", Image: "registry.example/shop/web:2.14", State: "running", User: "1000", Ports: []string{"0.0.0.0:8080->80/tcp"}},
		operations.ReportContainer{Runtime: "docker", Name: "traefik", Image: "traefik:v3.2", State: "running", Privileged: true, Ports: []string{"0.0.0.0:443->443/tcp"}, Flags: []string{"privileged"}})}
	var env []operations.ReportEnvVar
	for _, n := range []string{"DATABASE_URL", "HOME", "HTTP_PROXY", "LANG", "PATH", "SENTRY_RELEASE", "SHELL", "USER"} {
		env = append(env, operations.ReportEnvVar{Name: n, Processes: len(n), Files: len(n) % 3})
	}
	ev := reported("by name", 0, env...)
	r.Environment = &ev
	r.History = &operations.ReportHistory{Users: reported("by user", 0, storage.CommandHistoryUse{Username: "deploy", Shell: "bash", Commands: 1240, LastUnix: now - 9000}, storage.CommandHistoryUse{Username: "root", Shell: "bash", Commands: 388})}
	pr := reported("by name", 0, operations.ReportProcess{Name: "nginx", User: "www-data", Count: 8}, operations.ReportProcess{Name: "postgres", User: "postgres", Count: 14}, operations.ReportProcess{Name: "sshd", User: "root", Count: 2})
	r.Processes = &pr
	items := func(src string, total, n int, f func(int) (string, string)) *operations.ReportItems {
		out := &operations.ReportItems{}
		v := reflect.ValueOf(&out.ReportList.Items).Elem()
		v.Set(reflect.MakeSlice(v.Type(), n, n))
		for i := range n {
			a, b := f(i)
			v.Index(i).FieldByName("Name").SetString(a)
			v.Index(i).FieldByName("Value").SetString(b)
		}
		out.Source, out.Total, out.Order = src, max(n, total), "by name"
		return out
	}
	r.Listeners = items("", 0, 3, func(i int) (string, string) { return []string{"22/tcp", "80/tcp", "443/tcp"}[i], "0.0.0.0, ::" })
	r.Services = items("", 0, 4, func(i int) (string, string) {
		return []string{"cron", "nginx", "postgresql", "ssh"}[i] + ".service", "active, enabled"
	})
	pk := func(i int) (string, string) {
		return fmt.Sprintf("lib%c%c-dev-%d", 'a'+i%26, 'a'+i/26%26, i), fmt.Sprintf("1.%d.0-2ubuntu%d", i%40, i%7)
	}
	r.Packages = items("dpkg", 0, 640, pk)
	save("usual", r)

	// The same with commands and values.
	open, text := *r, func(v string) *string { return &v }
	open.Commands, open.Values, open.MaskedValues = true, true, 3
	op := reported("by name", 0, operations.ReportProcess{Name: "nginx", User: "www-data", Count: 8, Command: "nginx: worker process"},
		operations.ReportProcess{Name: "node", User: "deploy", Count: 2, Command: "node server.js --port 3000 --session-secret [redacted]"})
	oe := reported("by name", 0, operations.ReportEnvVar{Name: "DATABASE_URL", Value: text("[redacted]"), Processes: 2, Files: 1},
		operations.ReportEnvVar{Name: "LANG", Value: text("C.UTF-8"), Processes: 41}, operations.ReportEnvVar{Name: "LANG", Value: text("en_US.UTF-8"), Processes: 3, Files: 1})
	open.Processes, open.Environment = &op, &oe
	save("commands-and-values", &open)

	cut := *r
	f := *r.Findings
	f.Total = 1240
	for len(f.Items) < 500 {
		f.Items = append(f.Items, r.Findings.Items...)
	}
	f.Items = f.Items[:500]
	cut.Findings, cut.Packages = &f, items("dpkg", 7300, 5000, pk)
	save("cut", &cut)

	h2 := host
	h2.Online, h2.Note, h2.Tags, h2.Hostname, h2.LastSeenAtUnix = false, "", nil, "old-db-02", now-9*86400
	var miss []operations.ReportSection
	for i, s := range secs {
		s.CollectedAtUnix = 0
		switch i {
		case 1:
			s.CollectedAtUnix = now
		case 3:
			s.CollectedAtUnix, s.Old, s.Incomplete, s.Notes = now-9*86400, true, true, []string{"The agent could not read /root/.ssh: permission denied", "The last collection failed: the host did not answer"}
		case 4, 8:
			s.State, s.Needs = "not_permitted", "inventory:history"
		case 11:
			s.State = "left_out"
		case 9:
			s.State, s.Notes = "failed", []string{"The data could not be read."}
		default:
			s.State, s.Notes = "not_collected", []string{"The host was never asked for it."}
		}
		miss = append(miss, s)
	}
	h2.ArchivedAtUnix, h2.ArchivedBy = now-86400, "alice"
	none := reported[operations.AlertView]("the last seen first", 0)
	save("half-empty", &operations.HostReport{SchemaVersion: 1, GeneratedAtUnix: now, GeneratedBy: "victor", Host: h2, Sections: miss, SSH: r.SSH, Alerts: &none})

	hr := &operations.HostReport{}
	fill(reflect.ValueOf(hr).Elem(), hostile+"loooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooooong ")
	hr.Sections, hr.GeneratedAtUnix = secs, now
	save("hostile", hr)
}

// The dark cover waits for a choice; until then it must at least be drawn.
func TestDarkCover(t *testing.T) {
	var b bytes.Buffer
	if err := writeBook(&b, newBook(filled("text"), Chinese), darkCover); err != nil {
		t.Fatal(err)
	}
	if cover := pagesOf(t, b.Bytes())[0]; !strings.Contains(cover, "主机报告") || !strings.Contains(cover, website) {
		t.Errorf("cover: %s", cover)
	}
}
