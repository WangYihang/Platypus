package packageaudit

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

var now = time.Unix(1_800_000_000, 0)

func item(t *testing.T, kind, raw string) *storage.AuditItem {
	t.Helper()
	it, err := Items[kind](json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func pending(t *testing.T, raw string) Pending {
	t.Helper()
	var p Pending
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// found is the findings without the category, with severity and evidence.
func found(items []*storage.AuditItem) string {
	var out []string
	for _, f := range Evaluate(items) {
		out = append(out, fmt.Sprintf("%s %s %s: %s", strings.TrimPrefix(f.CheckID, Category+"."), f.Severity, f.Confidence, strings.ReplaceAll(f.Evidence, "\n", " | ")))
	}
	return strings.Join(out, "\n")
}

func only(t *testing.T, items []*storage.AuditItem, kind string) *Item {
	t.Helper()
	i := slices.IndexFunc(items, func(it *storage.AuditItem) bool { return it.Type == kind })
	if i < 0 {
		t.Fatalf("no %s in %d items", kind, len(items))
	}
	return items[i].Item.(*Item)
}

// None and not known are told apart in every way they can be confused.
func TestNumbers(t *testing.T) {
	for name, c := range map[string]struct{ pending, want string }{
		"nothing pending":           {`{"manager":"apt"}`, `{"manager":"apt","total":0,"listed":0,"security":"known","security_total":0}`},
		"some":                      {`{"manager":"dnf","updates":[{"name":"a"}],"updates_total":3,"security_total":1}`, `{"manager":"dnf","total":3,"listed":1,"security":"known","security_total":1}`},
		"some not marked":           {`{"manager":"apt","updates_total":3,"not_marked_total":2}`, `{"manager":"apt","total":3,"listed":0,"security":"partly_known","security_total":0,"not_marked":2}`},
		"never marked":              {`{"manager":"pacman","updates_total":2,"not_marked_total":2,"security_unknown":"does not mark"}`, `{"manager":"pacman","total":2,"listed":0,"security":"not_known","security_reason":"does not mark"}`},
		"never marked, none is due": {`{"manager":"pacman","security_unknown":"does not mark"}`, `{"manager":"pacman","total":0,"listed":0,"security":"known","security_total":0}`},
		"no lists":                  {`{"manager":"apt","unknown":"no lists"}`, `{"manager":"apt","unknown":"no lists","listed":0,"security":"not_known"}`},
	} {
		got, _ := json.Marshal(only(t, Complete(nil, pending(t, c.pending), now), TypeUpdates).Updates)
		if string(got) != c.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestFindings(t *testing.T) {
	unix := func(days int) string { return fmt.Sprint(now.Add(-time.Duration(days) * day).Unix()) }
	items := []*storage.AuditItem{
		item(t, rawLists, `{"manager":"dnf","repository":"baseos","refreshed_unix":`+unix(9)+`}`),
		item(t, rawLists, `{"manager":"dnf","repository":"removed","refreshed_unix":`+unix(400)+`}`),
		item(t, rawLists, `{"manager":"apt","repository":"","refreshed_unix":`+unix(500)+`}`),
		item(t, TypeRepository, `{"manager":"dnf","name":"baseos","urls":["https://a.example"],"enabled":true,"signed":"yes","path":"/r","line":1}`),
		item(t, TypeRepository, `{"manager":"dnf","name":"open","urls":["https://b.example"],"enabled":true,"signed":"no","setting":"gpgcheck=0","path":"/r","line":5}`),
		item(t, TypeRepository, `{"manager":"dnf","name":"worse","urls":["http://c.example"],"plain_http":true,"enabled":true,"signed":"no","setting":"gpgcheck=0","path":"/r","line":9}`),
		item(t, TypeRepository, `{"manager":"dnf","name":"plain","urls":["http://d.example"],"plain_http":true,"enabled":true,"signed":"not_known","path":"/r","line":13}`),
		item(t, TypeRepository, `{"manager":"dnf","name":"unused","urls":["http://e.example"],"plain_http":true,"enabled":false,"signed":"no","path":"/r","line":17}`),
		item(t, TypeFile, `{"path":"/etc/yum.repos.d","is_dir":true,"mode":493,"uid":0,"gid":0}`),
		item(t, TypeFile, `{"path":"/r","mode":438,"uid":0,"gid":0}`),
		item(t, TypeFile, `{"path":"/s","mode":420,"uid":7,"gid":0}`),
		item(t, TypeFile, `{"path":"/t","mode":436,"uid":0,"gid":8}`),
		item(t, rawRestart, `{"required":false,"running":"5.14.0-427.el9.x86_64","installed":["5.14.0-427.el9.x86_64","5.14.0-503.11.1.el9_5.x86_64"]}`),
	}
	p := pending(t, `{"manager":"dnf","updates_total":2,"security_total":1,"updates":[
		{"name":"zlib","installed":"1","available":"2","security":"no"},
		{"name":"openssl","installed":"3.0","available":"3.1","security":"yes","severity":"important","advisory":"RHSA-1"}]}`)
	items = Complete(items, p, now)
	want := `repository_writable high high: every user can write to /r (mode 0666) | user 7 can write to /s (mode 0644) | group 8 can write to /t (mode 0664)
repository_not_signed high high: worse in /r:9, gpgcheck=0, http://c.example | open in /r:5, gpgcheck=0, https://b.example
security_updates_pending medium high: pending updates that fix a security flaw: 1 of 2, as of 2027-01-06 | openssl 3.0 -> 3.1, important, RHSA-1
lists_outdated low high: last refreshed 2027-01-06, the list of baseos
restart_needed medium medium: A newer kernel is installed than the one that runs, worked out from the names of the installed kernels, running 5.14.0-427.el9.x86_64, newest installed 5.14.0-503.11.1.el9_5.x86_64
repository_over_http low high: plain in /r:13, http://d.example`
	if got := found(items); got != want {
		t.Errorf("findings:\n%s\nwant:\n%s", got, want)
	}
	if items[0].Type != TypeUpdates || only(t, items, TypeUpdate).Update.Name != "openssl" || slices.ContainsFunc(items, func(it *storage.AuditItem) bool { return it.Name == "/etc/yum.repos.d" }) {
		t.Errorf("order or files: %v", items[0])
	}
	old := Complete([]*storage.AuditItem{item(t, rawLists, `{"manager":"apk","refreshed_unix":`+unix(31)+`}`)}, Pending{Manager: "apk"}, now)
	if got := found(old); !strings.HasPrefix(got, "lists_outdated medium") {
		t.Error(got)
	}
	// Without an answer nothing is judged.
	if got := found(Complete(nil, Pending{Unknown: "too old"}, now)); got != "" {
		t.Error(got)
	}
}

// The collector for Windows has the updates itself.
func TestWindows(t *testing.T) {
	refreshed := fmt.Sprint(now.Add(-9 * day).Unix())
	windows := func(updates, restart string) []*storage.AuditItem {
		return []*storage.AuditItem{
			item(t, rawRestart, restart),
			item(t, rawLists, `{"manager":"windows","refreshed_unix":`+refreshed+`}`),
			item(t, rawPending, updates),
		}
	}
	items := windows(`{"manager":"windows","installed_unix":1790000000,"updates_total":2,"security_total":1,"updates":[
		{"name":"2027-01 累积更新","security":"yes","severity":"Critical","advisory":"KB1"},{"name":"Fix","security":"no"}]}`,
		`{"required":true,"reliable":true,"running":"Windows 20348.587"}`)
	items = Complete(items, *Answered(items), now)
	want := `security_updates_pending medium high: pending updates that fix a security flaw: 1 of 2, as of 2027-01-06 | 2027-01 累积更新, Critical, KB1
lists_outdated low high: last refreshed 2027-01-06
restart_needed medium high: The system asks for it, running Windows 20348.587`
	if got := found(items); got != want {
		t.Errorf("findings:\n%s\nwant:\n%s", got, want)
	}
	if u := only(t, items, TypeUpdates).Updates; u.InstalledUnix != 1790000000 || *u.Total != 2 {
		t.Errorf("%+v", u)
	}

	items = windows(`{"manager":"windows","unknown":"Windows has not searched for updates yet"}`, `{"required":false,"reliable":true,"running":"Windows 20348.587"}`)
	items = Complete(items, *Answered(items), now)
	if u := only(t, items, TypeUpdates).Updates; u.Total != nil || u.SecurityTotal != nil || u.Unknown == "" {
		t.Errorf("not known became a number: %+v", u)
	}
	if r := only(t, items, TypeRestart).Restart; r.State != NotNeeded {
		t.Errorf("%+v", r)
	}
	unread := kernels{Running: "Windows 20348.587"}
	if r := unread.restart(); r.State != NotKnown {
		t.Errorf("%+v", r)
	}
	if Answered(nil) != nil {
		t.Error("an answer without one")
	}
}

func TestRestart(t *testing.T) {
	for _, c := range []struct {
		running   string
		required  bool
		installed []string
		want      string
	}{
		{"6.8.0-49-generic", false, []string{"6.8.0-49-generic", "6.8.0-9-generic"}, NotNeeded},
		{"6.8.0-49-generic", false, []string{"6.8.0-49-generic", "6.8.0-50-lowlatency"}, NotNeeded},
		{"6.8.0-49-generic", false, []string{"6.8.0-49-generic", "6.8.0-100-generic"}, Needed},
		{"6.1.0-28-cloud-amd64", false, []string{"6.1.0-29-cloud-amd64"}, Needed},
		{"6.1.0-28-cloud-amd64", false, []string{"6.1.0-28-cloud-amd64", "6.1.0-29-amd64"}, NotNeeded},
		{"5.14.0-427.el9.x86_64", false, []string{"5.14.0-427.el9.x86_64", "5.14.0-427.13.1.el9_4.x86_64"}, Needed},
		{"6.12.4-arch1-1", false, []string{"6.12.5-arch1-1"}, Needed},
		{"6.4.0-150600.23.25-default", false, []string{"6.4.0-150600.23.7-default", "6.4.0-150600.23.25-default"}, NotNeeded},
		{"6.18.44-fc-v4990", false, []string{"6.8.0-49-generic"}, NotKnown},
		{"6.8.0-49-generic", false, nil, NotKnown},
		{"", false, []string{"6.8.0-49-generic"}, NotKnown},
		{"6.8.0-49-generic", true, nil, Needed},
	} {
		k := kernels{Required: c.required, Running: c.running, Installed: c.installed}
		if r := k.restart(); r.State != c.want {
			t.Errorf("%s with %v: %+v; want %s", c.running, c.installed, r, c.want)
		}
	}
}

func TestAutomatic(t *testing.T) {
	timer := func(name string) Setting { return Setting{Name: name, Value: "enabled"} }
	apt := func(install, lists string) Pending {
		return Pending{Manager: "apt", Settings: map[string]string{installPeriodic: install, listsPeriodic: lists}}
	}
	for name, c := range map[string]struct {
		p    Pending
		has  []Setting
		want string
	}{
		"apt installs":         {apt("1", "1"), []Setting{timer("apt-daily.timer"), timer("apt-daily-upgrade.timer")}, On},
		"apt without a timer":  {apt("1", "1"), nil, NotKnown},
		"apt refreshes":        {apt("0", "1"), []Setting{timer("apt-daily.timer")}, ListsOnly},
		"apt does nothing":     {apt("0", "0"), []Setting{timer("apt-daily.timer")}, Off},
		"apt did not answer":   {Pending{Manager: "apt", Unknown: "no lists"}, nil, NotKnown},
		"dnf installs":         {Pending{Manager: "dnf"}, []Setting{timer("dnf-automatic.timer"), {Name: "apply_updates", Value: "yes"}}, On},
		"dnf only downloads":   {Pending{Manager: "dnf"}, []Setting{timer("dnf-automatic.timer"), {Name: "apply_updates", Value: "no"}}, ListsOnly},
		"dnf is only set up":   {Pending{Manager: "dnf"}, []Setting{{Name: "apply_updates", Value: "yes"}}, Off},
		"zypper":               {Pending{Manager: "zypper"}, []Setting{{Name: "online_update", Value: "daily"}}, On},
		"windows installs":     {Pending{Manager: "windows"}, []Setting{{Name: "NotificationLevel", Value: "4"}, {Name: "wuauserv.Start", Value: "3"}}, On},
		"windows downloads":    {Pending{Manager: "windows"}, []Setting{{Name: "NotificationLevel", Value: "3"}}, ListsOnly},
		"windows is told not":  {Pending{Manager: "windows"}, []Setting{{Name: "NotificationLevel", Value: "1"}}, Off},
		"windows has it off":   {Pending{Manager: "windows"}, []Setting{{Name: "NotificationLevel", Value: "4"}, {Name: "wuauserv.Start", Value: "4"}}, Off},
		"windows is not set":   {Pending{Manager: "windows"}, []Setting{{Name: "NotificationLevel", Value: "0"}}, NotKnown},
		"nobody knows a thing": {Pending{}, nil, NotKnown},
	} {
		if got := automatic(c.p, c.has); got.State != c.want || got.Settings == nil {
			t.Errorf("%s: %+v; want %s", name, got, c.want)
		}
	}
}

func TestAPTWithoutChecks(t *testing.T) {
	repo := item(t, TypeRepository, `{"manager":"apt","name":"x","urls":["https://a.example"],"enabled":true,"signed":"yes","path":"/l","line":2}`)
	items := Complete([]*storage.AuditItem{repo}, Pending{Manager: "apt", Settings: map[string]string{unsigned[0]: "true", unsigned[1]: "false"}}, now)
	if got := found(items); got != "repository_not_signed medium high: x in /l:2, APT::Get::AllowUnauthenticated=true, https://a.example" {
		t.Error(got)
	}
}

func TestKeys(t *testing.T) {
	key := append([]byte{4, 0x60, 0, 0, 0, 1}, make([]byte, 300)...)
	name := "Example <a@example.com>"
	old := append([]byte{0x99, 1, 50}, key...) // two octets of length
	fresh := append([]byte{0xc6, 192, 306 - 192}, key...)
	long := append([]byte{0xc6, 255, 0, 0, 1, 50}, key...)
	user := append([]byte{0xb4, byte(len(name))}, name...)
	want := ""
	for i, b := range [][]byte{old, fresh, long} {
		b = append(append(slices.Clone(b), user...), old...)
		it := item(t, TypeKey, fmt.Sprintf(`{"manager":"apt","format":"openpgp","data":%q,"all_repositories":true,"path":"/k"}`, base64.StdEncoding.EncodeToString(b)))
		k := it.Item.(*Item).Key
		if want == "" {
			want = k.Fingerprint
		}
		if len(k.Fingerprint) != 40 || k.Fingerprint != want || k.Name != name || k.CreatedUnix != 0x60000000 || !k.AllRepositories || k.Error != "" {
			t.Errorf("%d: %+v", i, k)
		}
	}
	for name, data := range map[string]string{
		"not base64": "?", "not an OpenPGP key": "", "a broken OpenPGP key": base64.StdEncoding.EncodeToString(old[:40]),
		"an OpenPGP key of version 6": base64.StdEncoding.EncodeToString([]byte{0xc6, 6, 6, 0, 0, 0, 0, 0}),
	} {
		k := Key{}
		if k.read(formatOpenPGP, data); k.Error != name || k.Fingerprint != "" {
			t.Errorf("%s: %+v", name, k)
		}
	}
	if k := item(t, TypeKey, `{"manager":"apk","format":"pem","data":"AAAA","path":"/etc/apk/keys/a@b-1.rsa.pub"}`).Item.(*Item).Key; k.Name != "a@b-1.rsa" || len(k.Fingerprint) != 64 {
		t.Errorf("%+v", k)
	}
	if k := item(t, TypeKey, `{"manager":"pacman","format":"fingerprint","data":"abcd","path":"/p"}`).Item.(*Item).Key; k.Fingerprint != "ABCD" {
		t.Errorf("%+v", k)
	}
}

func FuzzKey(f *testing.F) {
	f.Add([]byte{0x99, 0, 1, 4})
	f.Fuzz(func(_ *testing.T, b []byte) {
		_ = new(Key).openPGP(b)
	})
}
