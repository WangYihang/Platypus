package main

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/jedisct1/go-minisign"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/server/sysplugins"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// allPlugins lists the bundled Linux plugins, as an agent that has them all
// does.
func allPlugins() ([]*v2pb.PluginInfo, error) {
	bundle := sysplugins.PrebuiltFS()
	raw, err := fs.ReadFile(bundle, "publisher.pub")
	if err != nil {
		return nil, err
	}
	key, err := minisign.DecodePublicKey(string(raw))
	if err != nil {
		return nil, fmt.Errorf("publisher.pub: %w", err)
	}
	files, err := fs.Glob(bundle, "*/*/plugin.yaml")
	if err != nil {
		return nil, err
	}
	var out []*v2pb.PluginInfo
	for _, file := range files {
		raw, err := fs.ReadFile(bundle, file)
		if err != nil {
			return nil, err
		}
		m, err := pluginbundle.ParseManifest(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if len(m.Runtime.OSTargets) > 0 && !slices.Contains(m.Runtime.OSTargets, "linux") {
			continue
		}
		info := &v2pb.PluginInfo{
			Id: m.ID, Name: m.Name, Author: m.Author.Name, Version: path.Base(path.Dir(file)), Enabled: true,
			Capabilities: pluginbundle.CapabilityIDsToStrings(m.DeclaredCapabilities()), PublisherKeyId: pluginbundle.HumanKeyID(key),
		}
		// The files come in the order of their version, so the last is kept.
		if n := len(out); n > 0 && out[n-1].GetId() == info.GetId() {
			out[n-1] = info
		} else {
			out = append(out, info)
		}
	}
	return out, nil
}

// handlers answers the server's calls in the name of h, in place of the
// plugin runtime. collected is called when the last collector was asked.
func (h host) handlers(plugins *installed, collected func()) agent.AgentHandlerDeps {
	return agent.AgentHandlerDeps{
		RPC: agent.AgentRPCHandlers{
			SysInfo: func(ctx context.Context, _ *v2pb.SysInfoRequest) *v2pb.SysInfoResponse {
				work(ctx, "sys info")
				return h.sysInfo()
			},
			Neighbours: func(context.Context, *v2pb.NeighboursRequest) *v2pb.NeighboursResponse { return h.neighbours() },
			ProcessList: func(_ context.Context, req *v2pb.ProcessListRequest) *v2pb.ProcessListResponse {
				return h.processes(int(req.GetTopN()))
			},
			Exec: func(context.Context, *v2pb.ExecRequest) *v2pb.ExecResponse {
				return &v2pb.ExecResponse{Stdout: fmt.Appendf(nil, "%s\n 10:12:44 up 40 days,  3:12,  1 user,  load average: 0.52, 0.58, 0.59\n", h.name())}
			},
			PluginCall: func(ctx context.Context, req *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
				work(ctx, req.GetMethod())
				answer, err := h.pluginCall(req.GetMethod(), req.GetPayload())
				if err != nil {
					return &v2pb.PluginCallResponse{Error: err.Error()}
				}
				if req.GetMethod() == lastCollector {
					collected()
				}
				res := &v2pb.PluginCallResponse{Payload: answer}
				if req.GetAcceptGzip() {
					zipped(res)
				}
				return res
			},
		},
		PluginMgmt: plugins.serve,
		PluginStream: func(_ context.Context, t v2pb.StreamType, stream io.ReadWriteCloser, _ []byte) (bool, error) {
			if t != v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN {
				return false, nil
			}
			return true, echo(stream)
		},
	}
}

// hanging is the agent of a host that is connected but answers nothing.
func hanging() agent.AgentHandlerDeps {
	return agent.AgentHandlerDeps{
		RPC: agent.AgentRPCHandlers{
			SysInfo: func(ctx context.Context, _ *v2pb.SysInfoRequest) *v2pb.SysInfoResponse { <-ctx.Done(); return nil },
			PluginCall: func(ctx context.Context, _ *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
				<-ctx.Done()
				return nil
			},
		},
		PluginMgmt: func(ctx context.Context, _ io.ReadWriteCloser, _ *v2pb.PluginMgmtRequest) error {
			<-ctx.Done()
			return ctx.Err()
		},
	}
}

// echo is a terminal that shows what is typed.
func echo(stream io.ReadWriteCloser) error {
	defer func() { _ = stream.Close() }()
	var answer proto.Message = &v2pb.ProcessOpenResponse{Pid: 4242}
	for {
		if err := link.WriteFrame(stream, answer); err != nil {
			return err
		}
		var in v2pb.ProcessFrame
		for in.GetStdin() == nil {
			if err := link.ReadFrame(stream, &in); err != nil {
				return nil //nolint:nilerr // the terminal was closed
			}
		}
		answer = &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: in.GetStdin()}}
	}
}

// pluginRequest has what the collectors are asked, of all of them.
type pluginRequest struct {
	Cursor     string           `json:"cursor"`
	MaxEntries int              `json:"max_entries"`
	MaxItems   int              `json:"max_items"`
	Sources    []string         `json:"sources"`
	Since      map[string]int64 `json:"since"`
	Now        int64            `json:"now"`
	MaxBytes   int              `json:"max_bytes"`
	Paths      []string         `json:"paths"`
}

// lastCollector is what the server asks for last after an agent connects, but
// for the packages when known vulnerabilities are on.
const lastCollector = "collect_services"

func (h host) pluginCall(method string, payload []byte) ([]byte, error) {
	var req pluginRequest
	if len(payload) > 0 {
		// Other plugins have other requests; only these fields count.
		_ = json.Unmarshal(payload, &req)
	}
	var answer any
	switch method {
	case "collect_env":
		answer = map[string]any{"processes": h.envProcesses(time.Now()), "done": true, "agent_pid": 700}
	case "collect_env_files":
		files := h.envFiles()
		answer = map[string]any{"files": files, "next_offset": len(files), "total": len(files), "done": true}
	case "collect_history":
		answer = h.historyPage(req)
	case "collect_ssh_config":
		answer = h.sshConfig()
	case "collect_ssh_keys":
		answer = h.sshKeys()
	case "collect_auth_events":
		answer = h.loginsPage(req)
	case "collect_autostart":
		answer = map[string]any{"items": h.autostart(), "done": true}
	case "collect_containers":
		answer = h.containersPage(req)
	case "write_proof":
		answer = map[string]any{"path": "/root/.platypus/proof.json", "bytes_written": 206, "status": "written"}
	case "install_reboot":
		answer = map[string]any{"status": "skipped", "path": "/etc/cron.d/platypus-agent", "command_len": 0}
	default:
		answer = h.fact(method, req)
	}
	return json.Marshal(answer)
}

// fact answers the collectors of facts.go.
func (h host) fact(method string, req pluginRequest) any {
	switch method {
	case lastCollector:
		return h.services()
	case "collect_network_security":
		return h.networkSecurity()
	case "firewall_state":
		return firewall()
	case "collect_package_audit":
		return h.packageAudit()
	case "pending_updates":
		return h.pendingUpdates()
	case "collect_hardware":
		return h.hardware()
	case "collect_credential_files":
		return h.credentialFiles()
	case "collect_devtools":
		return devtools()
	case "collect_git_repos":
		return items([]item{})
	case "hash_files":
		return h.hashFiles()
	case "file_contents":
		return h.fileContents(req)
	case "config_checksums":
		return h.checksums(req)
	case "list_installed":
		return h.packages()
	}
	return map[string]any{}
}

// page cuts items at the cursor, which counts them.
func page[T any](items []T, cursor string, most int) (out []T, next string, done bool) {
	from, _ := strconv.Atoi(cursor)
	from = min(from, len(items))
	to := min(from+most, len(items))
	return items[from:to], strconv.Itoa(to), to == len(items)
}

func (h host) historyPage(req pluginRequest) any {
	entries, next, done := page(h.history(), req.Cursor, max(req.MaxEntries, 1))
	rows := make([]map[string]any, len(entries))
	for i, e := range entries {
		rows[i] = map[string]any{
			"user": e.Username, "shell": e.Shell, "source_path": e.SourcePath, "entry_index": e.EntryIndex, "line_no": e.LineNo, "command": e.Command,
		}
	}
	return map[string]any{"entries": rows, "next_cursor": next, "done": done, "files_total": 3, "files_scanned": 3}
}

// loginsPage reads the logs as the collector does, newest first.
func (h host) loginsPage(req pluginRequest) any {
	now := req.Now
	if now == 0 {
		now = time.Now().Unix()
	}
	var events []*storage.AuthEvent
	statuses := make([]storage.AuthSourceStatus, 0, len(req.Sources))
	for _, source := range req.Sources {
		st := storage.AuthSourceStatus{Source: source, Path: source, Available: source != storage.AuthSourceAuthLog}
		if st.Available {
			st.CoversFromTs = new(now - int64(90*day/time.Second))
		} else {
			st.Reason = "not on this host"
		}
		statuses = append(statuses, st)
	}
	if slices.Contains(req.Sources, storage.AuthSourceUtmp) {
		events = append(events, &storage.AuthEvent{
			EventKey: fmt.Sprintf("utmp:%d", h), Source: storage.AuthSourceUtmp, Kind: storage.AuthKindSessionActive, User: admins[int(h)%len(admins)],
			TsUs: (now - 3600) * 1_000_000, TTY: "pts/0", RemoteIP: "10.0.0.7",
		})
	}
	events = append(events, h.loginsSince(req.Since, now)...)
	if slices.Contains(req.Sources, storage.AuthSourceJournal) {
		events = append(events, h.newLogins()...)
	}
	slices.Reverse(events)
	// The collector's pages end at 400 kB, about 1,000 events.
	out, next, done := page(events, req.Cursor, 1000)
	return map[string]any{"events": out, "next_cursor": next, "done": done, "errors": []string{}, "sources_status": statuses}
}

// loginsSince is what the logs in since recorded after the time given
// there, oldest first.
func (h host) loginsSince(since map[string]int64, now int64) []*storage.AuthEvent {
	oldest := now
	for _, s := range since {
		if s > 0 {
			oldest = min(oldest, s)
		}
	}
	var events []*storage.AuthEvent
	daySeconds := int64(day / time.Second)
	for d := oldest / daySeconds; d <= now/daySeconds; d++ {
		events = append(events, slices.DeleteFunc(h.logins(d), func(e *storage.AuthEvent) bool {
			s, asked := since[e.Source]
			return !asked || e.TsUs < s*1_000_000 || e.TsUs > now*1_000_000
		})...)
	}
	return events
}

func sortByTime(events []*storage.AuthEvent) {
	slices.SortStableFunc(events, func(a, b *storage.AuthEvent) int { return cmp.Compare(a.TsUs, b.TsUs) })
}

// newLogins are a dozen failed logins and one that succeeded, from the same
// address, when something new came to the host.
func (h host) newLogins() []*storage.AuthEvent {
	at := changedAt.Load()
	if at == 0 {
		return nil
	}
	out := make([]*storage.AuthEvent, 13)
	for i := range out {
		last := i == len(out)-1
		e := &storage.AuthEvent{
			Source: storage.AuthSourceJournal, Kind: storage.AuthKindLoginFailed, User: "root", RemoteIP: fmt.Sprintf("203.0.113.%d", int(h)%250+1), Service: "sshd", Method: "password",
			TsUs: (at - 60 + int64(i)) * 1_000_000, PID: 4000, EventKey: fmt.Sprintf("journal:new-%d-%d", h, i), UserKnown: new(true), Success: new(last),
		}
		if last {
			e.Kind = storage.AuthKindLogin
		}
		out[i] = e
	}
	return out
}

func (h host) sshConfig() any {
	keywords := []string{
		"Port", "PermitRootLogin", "PasswordAuthentication", "PubkeyAuthentication", "X11Forwarding", "UsePAM", "MaxAuthTries",
		"AllowTcpForwarding", "ClientAliveInterval", "LoginGraceTime", "MaxSessions", "PermitEmptyPasswords", "Ciphers", "MACs", "KexAlgorithms",
	}
	c := sshaudit.Config{
		SSHD:               sshaudit.SSHD{Path: "/usr/sbin/sshd", Installed: new(true), Version: new("OpenSSH_9.6p1"), ConfigPresent: true},
		Files:              []sshaudit.File{{Path: "/etc/ssh/sshd_config", Size: 3300, SHA256: token(h.rand("sshd"), 64), Mode: 0o644}},
		MatchBlocks:        []sshaudit.MatchBlock{},
		ExternalKeySources: []sshaudit.KeySource{},
		HostKeys:           []sshaudit.HostKey{{Path: "/etc/ssh/ssh_host_ed25519_key.pub", Type: "ED25519", Bits: new(int64(256)), Fingerprint: "SHA256:" + token(h.rand("host key"), 43)}},
		PrivateHostKeys:    []sshaudit.File{{Path: "/etc/ssh/ssh_host_ed25519_key", Mode: 0o600}},
		Warnings:           []sshaudit.Warning{},
	}
	for i, k := range keywords {
		value := "yes"
		if (int(h)+i)%3 == 0 {
			value = "no"
		}
		c.Settings = append(c.Settings, sshaudit.Setting{Keyword: k, Value: value, File: "/etc/ssh/sshd_config", Line: i + 10, Match: []string{}})
		c.Effective.Settings = append(c.Effective.Settings, sshaudit.EffectiveSetting{Keyword: k, Value: value, Origin: "config"})
	}
	c.Effective.Source = sshaudit.SourceSSHD
	c.EffectiveRoot = c.Effective
	return c
}

// sshKeys are 25 accounts of the system and four people with three keys.
func (h host) sshKeys() any {
	var items []any
	account := func(name, home, shell string, login bool) {
		a := sshaudit.Account{User: name, Home: home, Shell: shell, LoginShell: login, Source: "passwd", HomeDir: sshaudit.DirState{Status: sshaudit.DirStatusOK}, SSHDir: sshaudit.DirState{Status: "missing"}}
		if login {
			a.SSHDir = sshaudit.DirState{Status: sshaudit.DirStatusOK, Mode: 0o700}
		}
		items = append(items, withFields(a, map[string]any{"kind": "user"}))
	}
	for i := range 25 {
		account(fmt.Sprintf("daemon%02d", i), "/nonexistent", "/usr/sbin/nologin", false)
	}
	for i := range 4 {
		user := admins[(int(h)+i)%len(admins)]
		account(user, "/home/"+user, "/bin/bash", true)
		for n := range 3 {
			items = append(items, map[string]any{
				"kind": "authorized_key", "user": user, "file": "/home/" + user + "/.ssh/authorized_keys", "line": n + 1, "key_type": "ED25519",
				"bits": 256, "fingerprint": sshKeyOf(user, n), "comment": user + "@laptop", "options": []any{},
			})
		}
	}
	if changedAt.Load() > 0 {
		items = append(items, map[string]any{
			"kind": "authorized_key", "user": admins[int(h)%len(admins)], "file": "/home/" + admins[int(h)%len(admins)] + "/.ssh/authorized_keys", "line": 9, "key_type": "ED25519",
			"bits": 256, "fingerprint": "SHA256:" + token(h.rand("new key"), 43), "comment": "new", "options": []any{},
		})
	}
	return map[string]any{"items": items, "next_cursor": "", "done": true, "users_total": 29, "errors": []string{}}
}

// withFields is v as JSON with more fields.
func withFields(v any, more map[string]any) map[string]any {
	raw, _ := json.Marshal(v)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	maps.Copy(out, more)
	return out
}

func (h host) autostart() []any {
	r := h.rand("autostart")
	var items []any
	units := 110
	if changedAt.Load() > 0 {
		units += 3
	}
	for i := range units {
		name, kind, trigger := fmt.Sprintf("unit-%03d.service", i), storage.AutostartSystemd, "boot"
		e := storage.AutostartEntry{Scope: "system", User: "root", Path: "/usr/lib/systemd/system/" + name, Enabled: i%5 != 0}
		if i%10 == 0 {
			name, kind, trigger = fmt.Sprintf("job-%03d", i), storage.AutostartCron, "schedule"
			e.Path, e.Line, e.Schedule = "/etc/crontab", int64(i), "17 * * * *"
		}
		e.Name, e.Kind, e.Trigger = name, kind, trigger
		e.Commands = []storage.AutostartCommand{{Directive: "ExecStart", Command: fill(r, "/usr/sbin/unit-{n} --config /etc/unit/{t}.conf")}}
		items = append(items, withFields(e, map[string]any{"item": "entry"}))
	}
	return items
}

// containersPage asks each of the three runtimes in a call of its own, as the
// collector does.
func (h host) containersPage(req pluginRequest) any {
	switch req.Cursor {
	case "":
		return map[string]any{"items": h.containers(), "next_cursor": "1", "done": false}
	case "1":
		return map[string]any{"items": []any{map[string]any{"item": "runtime", "runtime": "podman", "status": "missing"}}, "next_cursor": "2", "done": false}
	}
	return map[string]any{"items": []any{map[string]any{"item": "runtime", "runtime": "cri", "status": "missing"}}, "next_cursor": "", "done": true}
}

// zipped is the agent's own compression of large answers.
func zipped(res *v2pb.PluginCallResponse) {
	if len(res.GetPayload()) < 4<<10 {
		return
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if _, err := zw.Write(res.GetPayload()); err == nil && zw.Close() == nil {
		res.Payload, res.PayloadGzip = buf.Bytes(), true
	}
}

// containers runs Docker on every third host.
func (h host) containers() []any {
	if h%3 != 0 {
		return []any{map[string]any{"item": "runtime", "runtime": "docker", "status": "missing"}}
	}
	r := h.rand("containers")
	items := []any{map[string]any{"item": "runtime", "runtime": "docker", "status": "ok", "version": "27.3.1"}}
	running := 12
	if changedAt.Load() > 0 {
		running++
	}
	for i := range running {
		image := fmt.Sprintf("registry.internal/app-%d:%s", i, token(r, 8))
		items = append(items,
			withFields(storage.Container{Runtime: "docker", ID: token(r, 64), Name: fmt.Sprintf("app-%d", i), Image: image, State: "running", Command: "/entrypoint.sh serve"}, map[string]any{"item": "container"}),
			withFields(storage.ContainerImage{Runtime: "docker", ID: "sha256:" + token(r, 64), Tags: []string{image}, Digests: []string{"sha256:" + token(r, 64)}, Size: 180 << 20, Created: "2026-10-01T00:00:00Z"}, map[string]any{"item": "image"}))
	}
	return items
}
