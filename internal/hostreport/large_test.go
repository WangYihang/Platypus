package hostreport

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// large is a report near its limits, with the texts that are hard to set:
// Chinese, Japanese, emoji, Arabic, long commands and long words.
func large() *operations.HostReport {
	const now = 1798106400
	texts := []string{
		"/usr/bin/python3 /opt/数据分析/每日报表.py --输出 /var/log/报表/2026年12月.xlsx --db postgres://report:[redacted]@db.internal:5432/orders",
		"java -Xms4g -Xmx4g -cp " + strings.Repeat("/opt/app/lib/spring-core-6.2.1.jar:", 25) + " com.example.Main",
		"bash -c 'for f in /srv/バックアップ/*.tar; do sha256sum \"$f\"; done' # 毎晩のバックアップ",
		"node server.js --token=" + strings.Repeat("eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9", 12),
		"notify --text '部署完成 🚀 مرحبا بالعالم'", "sshd: /usr/sbin/sshd -D [listener] 0 of 10-100 startups",
	}
	pick := func(i int) string { return texts[i%len(texts)] }
	r := &operations.HostReport{
		SchemaVersion: 1, GeneratedAtUnix: now, GeneratedBy: "王小明", Commands: true, Values: true, MaskedValues: 512,
		Host: operations.ReportHost{
			ID: "3f6c2a9e-7f0b-4d7e-9f61-0d5f7b1c2a11", Hostname: "web-shanghai-01", Project: "商城", Online: true, MachineID: "9b1f7c0e2d5a4c3b8e6f",
			FirstSeenAtUnix: now - 90*86400, LastSeenAtUnix: now, BootTimeUnix: now - 21*86400,
			Tags: []operations.HostTagView{{Key: "env", Value: "prod"}, {Key: "机房", Value: "上海"}}, Note: "商城的前端服务器。\n重启之前先在负载均衡上摘掉它。",
			Facts: []operations.HostFact{{Name: "Primary IP", Value: "10.20.0.11"}, {Name: "Operating system", Value: "linux"}, {Name: "Platform", Value: "ubuntu"}, {Name: "Kernel", Value: "6.8.0-51-generic"}, {Name: "CPU", Value: "AMD EPYC 7763 64-Core Processor"}, {Name: "Memory", Value: "31.3 GiB"}},
		},
	}
	names := []string{"findings", "autostart", "environment", "history", "processes", "packages"}
	titles := []string{"Security findings", "Autostart", "Environment variables", "Command history", "Processes", "Packages"}
	for i, name := range names {
		r.Sections = append(r.Sections, operations.ReportSection{Section: name, Title: titles[i], State: operations.ReportIncluded, CollectedAtUnix: now - 3600})
	}
	var fs []operations.ReportFinding
	var es []operations.ReportEntry
	var vs []operations.ReportEnvVar
	var ps []operations.ReportProcess
	for i := range 500 {
		fs = append(fs, operations.ReportFinding{Severity: []string{"critical", "high", "medium", "low"}[i/125], CheckID: "ssh_audit", FindingID: "ssh_audit.root_password_login", Title: "Root can log in with a password", Description: "PermitRootLogin yes with password authentication exposes root to password guessing.", Evidence: "/etc/ssh/sshd_config:34\n" + pick(i), Remediation: "Set PermitRootLogin prohibit-password."})
		es = append(es, operations.ReportEntry{Kind: "systemd", Name: fmt.Sprintf("任务-%d.service", i), Path: fmt.Sprintf("/etc/systemd/system/任务-%d.service", i), User: "deploy", Trigger: "boot", Enabled: true, Flags: []string{"reverse_shell"}, Commands: []storage.AutostartCommand{{Command: pick(i)}}})
		v := pick(i)
		vs = append(vs, operations.ReportEnvVar{Name: fmt.Sprintf("APP_SETTING_%d", i), Value: &v, Processes: i})
		ps = append(ps, operations.ReportProcess{Name: "app", User: "deploy", Command: pick(i), Count: 1 + i%4})
	}
	var cs []operations.ReportCommand
	for i := range 100 {
		cs = append(cs, operations.ReportCommand{AtUnix: now - int64(i)*60, Username: "root", Shell: "bash", Command: pick(i)})
	}
	var pk []operations.HostFact
	for i := range 5000 {
		pk = append(pk, operations.HostFact{Name: fmt.Sprintf("libexample%d-dev", i), Value: "1.24.0-2ubuntu7"})
	}
	el, vl, pl, cl := reported("as collected", 900, es...), reported("by name", 0, vs...), reported("by name", 0, ps...), reported("the newest first", 5000, cs...)
	r.Findings = &operations.ReportFindings{Counts: storage.SeverityCounts{Critical: 125, High: 125, Medium: 125, Low: 125}, ReportList: reported("the most severe first", 0, fs...)}
	r.Autostart, r.Environment, r.Processes = &el, &vl, &pl
	r.History = &operations.ReportHistory{Users: reported("the most commands first", 0, storage.CommandHistoryUse{Username: "root", Shell: "bash", Commands: 5000, LastUnix: now}), Recent: &cl}
	r.Packages = &operations.ReportItems{Source: "dpkg", ReportList: reported("by name", 7000, pk...)}
	return r
}
