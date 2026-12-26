package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5" //nolint:gosec // G501: what dpkg compares with
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The answers here have the form and about the size of what the plugins
// answered on a real host (loadtest truth), for a server with more on it than
// the container that was measured.
const (
	servicesPerHost  = 150
	packagesPerHost  = 600
	listenersPerHost = 14
	// filesAlike are watched files that every host has with the same content, as
	// their package delivers them; filesOwn are those that differ.
	filesAlike, filesOwn = 150, 20
)

// takes is how long a real host needed for each answer after its first
// connection, in milliseconds: the server works for few hosts at once, so the
// time that each takes decides how long all take.
var takes = map[string]int{
	"collect_auth_events": 95, "collect_autostart": 470, "collect_containers": 50, "collect_credential_files": 280, "collect_devtools": 285, "collect_env": 125,
	"collect_git_repos": 160, "collect_hardware": 240, "collect_history": 195, "collect_network_security": 265, "collect_package_audit": 165, "collect_services": 370,
	"collect_ssh_config": 215, "collect_ssh_keys": 25, "file_contents": 200, "firewall_state": 125, "hash_files": 410, "install_reboot": 85, "pending_updates": 1475, "write_proof": 95,
	"sys info": 300, "install": 20,
}

// work passes the time that a real host needs for what.
func work(ctx context.Context, what string) {
	if ms := takes[what]; ms > 0 {
		pause(ctx, time.Duration(ms)*time.Millisecond)
	}
}

type item = map[string]any

func items(of []item) map[string]any {
	return item{"items": of, "next_cursor": "", "done": true, "truncated": false, "owner_missing": false}
}

func (h host) services() any {
	r := h.rand("services")
	out := make([]item, servicesPerHost)
	for i := range out {
		s := item{"name": fmt.Sprintf("unit-%03d.service", i), "load": "loaded", "active": "active", "sub": "running", "result": "success", "restarts": 0, "changed_at_unix": 1_798_000_000 + r.IntN(1e5)}
		if i%3 == 0 {
			s["active"], s["sub"] = "inactive", "dead"
		}
		out[i] = s
	}
	return item{"manager": "systemd", "items": out, "next_cursor": "", "done": true}
}

// certificate is one for all hosts: making one costs more than all the rest.
var certificate = sync.OnceValue(func() string {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return ""
	}
	of := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "app.internal"}, DNSNames: []string{"app.internal"},
		NotBefore: time.Now().Add(-day), NotAfter: time.Now().Add(300 * day),
	}
	der, err := x509.CreateCertificate(rand.Reader, of, of, key.Public(), key)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(der)
})

func (h host) networkSecurity() any {
	r := h.rand("network")
	var out []item
	for i := range listenersPerHost {
		address, port := "0.0.0.0", 8000+i
		if i%2 == 0 {
			address, port = "127.0.0.1", 9000+r.IntN(900)
		}
		out = append(out, item{
			"item": "listener", "proto": "tcp", "address": address, "port": port,
			"programs": []item{{"name": pick(r, daemons)[1], "user": "app", "unit": fmt.Sprintf("unit-%03d.service", i)}},
		})
	}
	return items(append(out,
		item{"item": "resolver_file", "path": "/etc/resolv.conf", "target": "", "mode": 0o644, "uid": 0},
		item{"item": "resolver", "address": "10.0.0.2", "path": "/etc/resolv.conf", "line": 1},
		item{"item": "resolver", "address": "10.0.0.3", "path": "/etc/resolv.conf", "line": 2},
		item{"item": "certificate", "path": "/etc/ssl/certs/app.pem", "der": certificate(), "more": 0},
		item{"item": "count", "name": "trusted_authorities", "value": 149},
	))
}

func firewall() any {
	family := func(name string) item {
		return item{"family": name, "state": "filtering", "backend": "nft", "rules": 23, "reason": ""}
	}
	return item{"families": []item{family("ipv4"), family("ipv6")}}
}

func (h host) packageAudit() any {
	r := h.rand("package audit")
	out := []item{{"item": "file", "path": "/etc/apt", "is_dir": true, "mode": 0o755, "uid": 0, "gid": 0}}
	for i := range 6 {
		path := fmt.Sprintf("/etc/apt/sources.list.d/source-%d.sources", i)
		out = append(out,
			item{"item": "file", "path": path, "is_dir": false, "mode": 0o644, "uid": 0, "gid": 0},
			item{"item": "repository", "manager": "apt", "name": fmt.Sprintf("stable-%d main", i), "urls": []string{"https://mirror.internal/debian"}, "urls_total": 1, "plain_http": false, "enabled": true, "signed": "yes", "keys": []string{"/usr/share/keyrings/debian-archive-keyring.pgp"}, "login": false, "path": path, "line": 1})
	}
	for i := range 18 {
		sum := md5.Sum([]byte{byte(i)}) //nolint:gosec // G401: only a number
		out = append(out, item{"item": "key", "manager": "apt", "format": "fingerprint", "data": hex.EncodeToString(sum[:]), "all_repositories": true, "path": fmt.Sprintf("/etc/apt/trusted.gpg.d/key-%d.asc", i)})
	}
	return items(append(out,
		item{"item": "automatic", "name": "apt-daily-upgrade.timer", "value": "enabled", "path": "/etc/systemd/system/timers.target.wants/apt-daily-upgrade.timer"},
		item{"item": "lists", "manager": "apt", "repository": "", "refreshed_unix": 1_798_000_000 + r.IntN(1e5)},
		item{"item": "restart", "required": r.IntN(4) == 0, "running": "6.8.0-45-generic", "installed": []string{"6.8.0-45-generic"}}))
}

func (h host) pendingUpdates() any {
	r := h.rand("updates")
	n := r.IntN(40)
	updates := make([]item, n)
	for i := range updates {
		updates[i] = item{"name": fmt.Sprintf("package-%03d", i*7), "arch": "amd64", "installed": "1.2.3-1", "available": "1.2.4-1", "security": []string{"yes", "no", "no", "no"}[i%4]}
	}
	return item{"manager": "apt", "updates": updates, "updates_total": n, "security_total": (n + 3) / 4, "not_marked_total": 0, "patches": []item{}, "keys": []item{}, "settings": item{}}
}

func (h host) hardware() any {
	r := h.rand("hardware")
	weak := make([]item, 19)
	for i := range weak {
		weak[i] = item{"name": fmt.Sprintf("weakness_%d", i), "state": "Not affected"}
	}
	id := token(r, 32)
	out := []item{
		{"item": "boot", "boot_id": id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:], "booted_at_unix": 1_794_000_000, "kernel": "6.8.0-45-generic", "command_line": "root=/dev/vda1 ro quiet"},
		{"item": "cpu", "model": "Intel(R) Xeon(R) Platinum 8375C CPU @ 2.90GHz", "vendor": "GenuineIntel", "sockets": 1, "cores": 4, "threads": 8, "microcode": "0x1", "vulnerabilities": weak},
		{"item": "memory", "total_bytes": 16 << 30},
		{"item": "system"},
	}
	for i := range 13 {
		out = append(out, item{"item": "pci", "address": fmt.Sprintf("0000:00:%02x.0", i), "class": "020000", "vendor_id": "1af4", "device_id": "1041", "subsystem_id": "1af4:1041", "driver": "virtio-pci"})
	}
	for i := range 3 {
		out = append(out, item{"item": "disk", "name": "vd" + string(rune('a'+i)), "kind": "disk", "serial": token(r, 16), "size_bytes": 200 << 30, "rotational": false, "health": item{"missing": "virtual"}})
	}
	return items(out)
}

func (h host) credentialFiles() any {
	var out []item
	for i := range 4 {
		user := admins[(int(h)+i)%len(admins)]
		out = append(out, item{"item": "file", "kind": "cloud", "user": user, "path": "/home/" + user + "/.aws/credentials", "certain": true, "owner": user, "uid": 1000 + i, "gid": 1000 + i, "mode": 0o600, "size": 204, "mtime_unix": 1_796_709_044, "closed_by": "", "dirs_unknown": false, "flags": []string{}})
	}
	return items(out)
}

func devtools() any {
	var out []item
	for _, name := range []string{"perl", "git", "python", "node", "go", "gcc"} {
		out = append(out, item{"item": "tool", "tool": name, "version": "5.40.1", "path": "/usr/bin/" + name, "source": "package", "package": name, "package_version": "5.40.1-6", "arch": "amd64", "user": "", "default": true})
	}
	return items(out)
}

func (h host) packages() any {
	r := h.rand("packages")
	out := make([]item, packagesPerHost)
	for i := range out {
		name := fmt.Sprintf("package-%03d", i)
		// Hosts of one system have most versions in common.
		version := fmt.Sprintf("1.%d.0-1", i%30)
		if r.IntN(20) == 0 {
			version = fmt.Sprintf("1.%d.%d-1", i%30, r.IntN(5)+1)
		}
		out[i] = item{"name": name, "version": version, "arch": "amd64", "source": name}
	}
	return item{"packages": out, "backend": "apt"}
}

// watched is a file as the plugin reports it.
type watched struct {
	path, text string
	sha256     string
	pack, md5  string
}

func (w watched) item() item {
	return item{"path": w.path, "type": "file", "sha256": w.sha256, "size": len(w.text), "mode": 0o644, "uid": 0, "gid": 0, "mtime_unix": 1_796_709_044}
}

func newWatched(path, text, pack string) watched {
	sha, sum := sha256.Sum256([]byte(text)), md5.Sum([]byte(text)) //nolint:gosec // G401: what dpkg compares with
	return watched{path: path, text: text, sha256: hex.EncodeToString(sha[:]), pack: pack, md5: hex.EncodeToString(sum[:])}
}

// alike are the files that every host has. Their package says with an MD5 what
// it delivered, so the server compares the content.
var alike = sync.OnceValue(func() []watched {
	r := host(0).rand("files alike")
	out := make([]watched, filesAlike)
	for i := range out {
		dir := []string{"/etc/pam.d/service-%03d", "/etc/cron.d/job-%03d", "/etc/security/part-%03d.conf", "/etc/sysctl.d/%03d.conf", "/etc/apparmor.d/program-%03d"}[i%5]
		text := strings.Builder{}
		for n := 200 + r.IntN(4000); text.Len() < n; {
			fmt.Fprintf(&text, "# %s\nsetting_%d = %s\n", fill(r, pick(r, commands)), text.Len(), token(r, 8))
		}
		out[i] = newWatched(fmt.Sprintf(dir, i), text.String(), fmt.Sprintf("package-%03d", i))
	}
	return out
})

func (h host) files() []watched {
	r := h.rand("files")
	out := slices.Clone(alike())
	changed := ""
	if at := changedAt.Load(); at > 0 {
		changed = fmt.Sprintf("changed at %d\n", at)
	}
	for i := range filesOwn {
		text := strings.Builder{}
		for n := 200 + r.IntN(2000); text.Len() < n; {
			text.WriteString(fill(r, pick(r, commands)) + "\n")
		}
		out = append(out, newWatched(fmt.Sprintf("/etc/systemd/system/own-%02d.service", i), text.String()+changed, ""))
	}
	return out
}

func (h host) hashFiles() any {
	files := h.files()
	out := make([]item, 0, len(files)+40)
	for _, w := range files {
		out = append(out, w.item())
	}
	for i := range 20 {
		out = append(out,
			item{"path": fmt.Sprintf("/etc/systemd/system/multi-user.target.wants/unit-%02d.service", i), "type": "link", "target": "/usr/lib/systemd/system/unit.service", "size": 0, "mode": 0, "mtime_unix": 0},
			item{"path": fmt.Sprintf("/etc/profile.d/part-%02d", i), "type": "dir", "size": 0, "mode": 0o755, "uid": 0, "gid": 0, "mtime_unix": 0})
	}
	return item{"items": out, "next_cursor": "", "done": true}
}

func (h host) askedFiles(paths []string) []watched {
	want := map[string]bool{}
	for _, p := range paths {
		want[p] = true
	}
	return slices.DeleteFunc(h.files(), func(w watched) bool { return !want[w.path] })
}

func (h host) fileContents(req pluginRequest) any {
	out := []item{}
	size := 0
	done := true
	for _, w := range h.askedFiles(req.Paths) {
		if req.MaxBytes > 0 && size > req.MaxBytes*3/4 {
			done = false
			break
		}
		it := w.item()
		it["content"] = base64.StdEncoding.EncodeToString([]byte(w.text))
		size += len(w.text) * 3 / 2
		out = append(out, it)
	}
	return item{"items": out, "next_cursor": "", "done": done}
}

func (h host) checksums(req pluginRequest) any {
	out := []item{}
	for _, w := range h.askedFiles(req.Paths) {
		if w.pack != "" {
			out = append(out, item{"path": w.path, "package": w.pack, "sum": w.md5})
		}
	}
	return item{"manager": "apt", "files": out}
}

func (h host) neighbours() *v2pb.NeighboursResponse {
	out := &v2pb.NeighboursResponse{}
	for i := range 20 {
		n := int(h)&^31 + i
		out.Neighbours = append(out.Neighbours, &v2pb.Neighbour{
			Mac: fmt.Sprintf("02:00:00:%02x:%02x:%02x", n>>16&255, n>>8&255, n&255), Address: fmt.Sprintf("10.%d.%d.%d", n>>16&255, n>>8&255, n&255),
			Interface: "eth0", AgeSeconds: 12, Router: i == 0,
		})
	}
	return out
}
