package alerts

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/credentialfiles"
	"github.com/WangYihang/Platypus/internal/hostfacts/devtools"
	"github.com/WangYihang/Platypus/internal/hostfacts/gitrepos"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// audited stores a collection of a kind whose items are in
// host_audit_items, each given as its type and JSON, and evaluates it.
func (w *world) audited(kind string, cover hostaudit.Coverage, lines ...string) {
	w.Helper()
	items := make([]*storage.AuditItem, len(lines))
	for i, line := range lines {
		typ, raw, _ := strings.Cut(line, " ")
		items[i] = w.auditItem(kind, typ, json.RawMessage(raw))
	}
	snap := w.snapshot(hostaudit.Audit{Coverage: cover}, items)
	w.must(w.db.HostAudits(kind).Save(w.Context(), snap, items, nil))
	w.recorded(kind)
	w.poll()
}

func (w *world) auditItem(kind, typ string, raw json.RawMessage) *storage.AuditItem {
	w.Helper()
	var it *storage.AuditItem
	var err error
	switch kind {
	case storage.InventoryKindCredentialFiles:
		it, err = credentialfiles.Item(raw)
	case storage.InventoryKindDeveloperTools:
		it, err = devtools.Item(raw)
	case storage.InventoryKindGitRepositories:
		it, err = gitrepos.Item(raw)
	case storage.InventoryKindHardware:
		it, err = hardware.Item(typ, raw)
	case storage.InventoryKindNetworkSecurity:
		it, err = networksecurity.Items[typ](raw)
	case storage.InventoryKindPackageAudit:
		it, err = packageaudit.Items[typ](raw)
	}
	w.must(err)
	return it
}

func TestAuditChanges(t *testing.T) {
	var all hostaudit.Coverage
	for kind, tc := range map[string]struct{ before, after, want []string }{
		storage.InventoryKindCredentialFiles: {
			[]string{`file {"kind":"cloud","user":"ada","path":"/home/ada/.aws/credentials","mode":384,"uid":1000,"gid":1000,"size":1}`},
			[]string{
				`file {"kind":"cloud","user":"ada","path":"/home/ada/.aws/credentials","mode":420,"uid":1000,"gid":1000,"size":2}`,
				`file {"kind":"git","user":"ada","path":"/home/ada/.git-credentials","mode":384}`,
			},
			[]string{"changed Credential file /home/ada/.aws/credentials [mode]", "added Credential file /home/ada/.git-credentials [mode]"},
		},
		storage.InventoryKindDeveloperTools: {
			[]string{`tool {"tool":"node","version":"20.1.0","path":"/home/ada/.nvm/v20.1.0","source":"nvm","user":"ada"}`, `tool {"tool":"go","version":"1.24","path":"/usr/local/go","source":"directory"}`},
			[]string{`tool {"tool":"node","version":"22.0.0","path":"/home/ada/.nvm/v22.0.0","source":"nvm","user":"ada"}`, `tool {"tool":"go","version":"","path":"/usr/local/go","source":"directory"}`},
			// The version of go is not known this time.
			[]string{"changed Tool node in /home/ada/.nvm/v22.0.0 [version]"},
		},
		storage.InventoryKindGitRepositories: {
			[]string{`repository {"type":"normal","path":"/srv/app","mode":493,"branch":"main","commit":"a","fetched_unix":1,"remotes":[{"name":"origin","url":"https://a.example/x"}]}`},
			[]string{`repository {"type":"normal","path":"/srv/app","mode":493,"branch":"main","commit":"b","fetched_unix":2,"remotes":[{"name":"origin","url":"https://b.example/x"}]}`},
			[]string{"changed Repository /srv/app [commit remotes]"},
		},
		storage.InventoryKindHardware: {
			[]string{
				`boot {"boot_id":"1","kernel":"6.1.0","booted_at_unix":5,"command_line":"quiet"}`, `memory {"total_bytes":16700000000}`,
				`disk {"name":"sda","kind":"disk","serial":"S1","size_bytes":500000000000}`, `disk {"name":"sdb","kind":"disk","serial":"S2","size_bytes":500000000000}`,
				`disk {"name":"loop0","kind":"loop"}`, `usb {"address":"1-1","vendor_id":"0951","product_id":"1666","serial":"U1"}`,
			},
			[]string{
				`boot {"boot_id":"2","kernel":"6.1.1","booted_at_unix":9,"command_line":"quiet"}`, `memory {"total_bytes":16690000000}`,
				// The first disk is gone, and the second has its name.
				`disk {"name":"sda","kind":"disk","serial":"S2","size_bytes":500000000000}`,
				`usb {"address":"1-2","vendor_id":"0951","product_id":"1666","serial":"U2"}`,
			},
			[]string{
				"changed Kernel [version]", "removed Disk sda [serial size]", "added USB device 0951:1666 []", "removed USB device 0951:1666 []",
			},
		},
		storage.InventoryKindNetworkSecurity: {
			[]string{
				`listener {"proto":"tcp","address":"0.0.0.0","port":22,"scope":"all","programs":[{"name":"sshd","user":"root"}]}`,
				`listener {"proto":"tcp","address":"127.0.0.1","port":40001,"scope":"loopback","programs":[{"name":"node","user":"ada"}]}`,
				`resolver {"address":"9.9.9.9","path":"/etc/resolv.conf","line":1}`,
			},
			[]string{
				`listener {"proto":"tcp","address":"0.0.0.0","port":22,"scope":"all","programs":[]}`,
				`listener {"proto":"tcp6","address":"::","port":6379,"scope":"all","programs":[{"name":"redis-server","user":"redis","unit":"redis.service"}]}`,
				// The system gave out another number, and one for a question.
				`listener {"proto":"tcp","address":"127.0.0.1","port":40002,"scope":"loopback","programs":[{"name":"node","user":"ada"}]}`,
				`listener {"proto":"udp","address":"0.0.0.0","port":51234,"scope":"all","programs":[]}`,
				`resolver {"address":"1.1.1.1","path":"/etc/resolv.conf","line":1}`,
			},
			[]string{"added Port 6379/tcp on [::] [programs reach]", "added DNS server 1.1.1.1 []", "removed DNS server 9.9.9.9 []"},
		},
		storage.InventoryKindPackageAudit: {
			[]string{`repository {"manager":"apt","name":"x","path":"/etc/apt/sources.list","urls":["https://a.example"],"enabled":true,"signed":"yes"}`},
			[]string{
				`repository {"manager":"apt","name":"x","path":"/etc/apt/sources.list","urls":["http://b.example"],"enabled":true,"signed":"yes"}`,
				`key {"manager":"apt","fingerprint":"AB12","name":"Example","all_repositories":true,"path":"/etc/apt/trusted.gpg.d/x.gpg"}`,
			},
			[]string{"changed Package source x in /etc/apt/sources.list [urls]", "added Package key Example [all_repositories fingerprint]"},
		},
	} {
		t.Run(kind, func(t *testing.T) {
			w := newItemsWorld(t)
			w.audited(kind, all, tc.before...)
			w.wantChanged()
			w.audited(kind, all, tc.after...)
			for _, c := range w.wantChanged(tc.want...) {
				for _, d := range c.Details {
					if d.Private != (d.Field == "serial") {
						t.Errorf("%s: private %v", d.Field, d.Private)
					}
				}
			}
			// What could not be read is not gone.
			var cut hostaudit.Coverage
			cut.Missing("the rest")
			w.audited(kind, cut)
			w.audited(kind, cut)
			w.wantChanged()
		})
	}
}

// A host whose updates are never known still has its sources compared.
func TestWhatIsBesideTheItems(t *testing.T) {
	w := newItemsWorld(t)
	var cover hostaudit.Coverage
	cover.Missing("the pending updates are not known: no answer")
	source := `repository {"manager":"apt","name":"x","path":"/etc/apt/a.list","urls":["https://a.example"],"enabled":true,"signed":"yes"}`
	w.audited(storage.InventoryKindPackageAudit, cover, source)
	w.audited(storage.InventoryKindPackageAudit, cover)
	w.wantChanged("removed Package source x in /etc/apt/a.list [enabled signed urls]")
}
