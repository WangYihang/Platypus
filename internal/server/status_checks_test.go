package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/datadisk"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

type fakeDisks struct {
	disks  []datadisk.Disk
	failed []string
}

func (d *fakeDisks) All() ([]datadisk.Disk, []string) { return d.disks, d.failed }
func (d *fakeDisks) Now() []datadisk.Disk             { return d.disks }
func (d *fakeDisks) Parts() []datadisk.Part {
	return []datadisk.Part{{Name: "recordings", Bytes: 71 << 30}}
}

// said has each row as "name about state reason", for one look.
func said(rows []checks.Check, err error) string {
	var out []string
	for _, c := range rows {
		out = append(out, strings.Join(strings.Fields(fmt.Sprint(c.Name, " ", c.About, " ", c.State, " ", c.Reason.Code)), " "))
	}
	if err != nil {
		out = append(out, err.Error())
	}
	return strings.Join(out, ", ")
}

type statusFixture struct {
	*statusChecks
	t     *testing.T
	fails map[string]error
	room  *fakeDisks
}

func newStatus(t *testing.T) *statusFixture {
	t.Helper()
	db := storagetest.OpenDB(t)
	f := &statusFixture{t: t, fails: map[string]error{}, room: &fakeDisks{disks: []datadisk.Disk{{Path: "/data", Holds: []string{"data", "database"}, Free: 60 << 30, Total: 80 << 30}}}}
	var probes []ops.Check
	for _, name := range []string{"database", "migrations", "database_writes", "data_dir", "objects"} {
		probes = append(probes, ops.Check{Name: name, Fn: func(context.Context) error { return f.fails[name] }})
	}
	cfg := &config.Options{DataDir: "/data", ExternalAddr: "platypus.example.com:443", ReleaseURL: "https://x.example", ObjectsBackend: objstore.BackendLocal}
	f.statusChecks = &statusChecks{
		cfg: cfg, db: db, settings: settings.New(db, cfg), probes: ops.NewProbes(probes...), disks: f.room, running: "v2.8.0", now: time.Now,
	}
	return f
}

func (f *statusFixture) want(source checks.Source, want string) checks.Check {
	f.t.Helper()
	rows, err := source(f.t.Context())
	if got := said(rows, err); got != want {
		f.t.Errorf("got  %s\nwant %s", got, want)
	}
	if len(rows) == 0 {
		return checks.Check{}
	}
	return rows[0]
}

func TestDatabaseAndFilesChecks(t *testing.T) {
	f := newStatus(t)
	f.want(f.database, "database ok database_ok")
	f.want(f.files, "files ok files_local_ok")
	f.fails["database_writes"] = errors.New("no")
	f.want(f.database, "database problem database_not_written")
	f.fails["migrations"] = errors.New("no")
	f.want(f.database, "database problem database_structure")
	f.fails["database"] = errors.New("no")
	f.want(f.database, "database problem database_down")

	// The disk is the cause only while it is full.
	f.fails["data_dir"] = errors.New(ops.DataDirFull)
	if c := f.want(f.files, "files problem files_full"); c.Cause != "" {
		t.Errorf("cause %q with enough room", c.Cause)
	}
	f.room.disks[0].Level = datadisk.Critical
	if c := f.want(f.files, "files problem files_full"); c.Cause != "disk" {
		t.Errorf("cause %q", c.Cause)
	}
	f.fails["data_dir"] = errors.New("no")
	f.want(f.files, "files problem files_not_writable")

	f.cfg.ObjectsBackend = objstore.BackendS3
	f.want(f.files, "files ok files_s3_ok")
	f.want(f.dataDir, "data_dir problem files_not_writable")
	f.fails["objects"], f.fails["data_dir"] = errors.New("no"), nil
	f.want(f.files, "files problem files_s3_down")
	f.want(f.dataDir, "")
}

func TestDiskCheck(t *testing.T) {
	f := newStatus(t)
	f.want(f.disk, "disk /data ok disk_ok")
	f.room.disks[0].Level = datadisk.Low
	f.want(f.disk, "disk /data warning disk_low_part")
	f.room.disks[0].Level = datadisk.Critical
	if c := f.want(f.disk, "disk /data problem disk_low_part"); c.Reason.Values["largest_part"] != "recordings" {
		t.Errorf("%+v", c.Reason)
	}
	f.room.disks, f.room.failed = nil, []string{"/data", "/data/spool/recordings", "/db"}
	f.want(f.disk, "disk /data unknown disk_unreadable, disk /db unknown disk_unreadable")
}

func TestBackupCheck(t *testing.T) {
	f := newStatus(t)
	f.want(f.backup, "") // the server is new
	f.now = func() time.Time { return time.Now().AddDate(0, 0, 40) }
	f.want(f.backup, "backup warning backup_none")
	must(t, f.db.SetState(t.Context(), storage.StateLastBackup, storage.LastBackup{At: time.Now(), Bytes: 5}))
	f.want(f.backup, "backup warning backup_old")
	f.now = time.Now
	f.want(f.backup, "backup ok backup_ok")
	f.cfg.DatabaseURL = "postgres://db.example/platypus"
	f.want(f.backup, "backup unknown backup_postgres")
	admin, err := storage.EnsureSystemUser(t.Context(), f.db)
	must(t, err)
	must(t, f.settings.Set(t.Context(), settings.KeyBackupWarnDays, "0", admin))
	f.want(f.backup, "")
}

func TestSecurityCheck(t *testing.T) {
	f := newStatus(t)
	f.want(f.security, "security unknown security_unknown")
	known := storage.NewVersion{AnsweredAt: time.Now(), CheckedAt: time.Now()}
	set := func() { must(t, f.db.SetState(t.Context(), storage.StateNewVersion, known)) }
	set()
	f.want(f.security, "security ok security_ok")
	known.AnsweredAt = time.Now().Add(-answerOld - time.Hour)
	set()
	f.want(f.security, "security unknown security_unknown_since")
	known.Version, known.SecureFrom = "v2.8.1", "v2.8.1"
	set()
	f.want(f.security, "security warning security_fix")
	f.running = "dev"
	f.want(f.security, "")
}

func TestCertificateCheck(t *testing.T) {
	f := newStatus(t)
	f.want(f.certificate, "") // behind a proxy
	leaf := &x509.Certificate{DNSNames: []string{"platypus.example.com"}}
	f.cert = func() *tls.Certificate { return &tls.Certificate{Leaf: leaf} }
	for _, c := range []struct {
		days int
		own  bool
		want string
	}{
		{80, false, "ok certificate_ok"},
		{13, false, "warning certificate_ends"},
		{-1, false, "problem certificate_ended"},
		{9, true, "ok certificate_ok"}, // it is renewed now
		{4, true, "warning certificate_ends"},
	} {
		leaf.NotAfter, leaf.Subject = time.Now().AddDate(0, 0, c.days), pkix.Name{}
		if c.own {
			leaf.Subject.CommonName = ingressCertName
		}
		f.want(f.certificate, "certificate "+c.want)
	}
}

func TestChannelChecks(t *testing.T) {
	f := newStatus(t)
	f.want(f.channels, "")
	db, now := f.db.Alerts(), time.Now().UTC().Truncate(time.Millisecond)
	add := func(name string) string {
		ch := &storage.AlertChannel{Name: name, Kind: "json", Enabled: true, Language: "en-US", TimeZone: "UTC", Events: []string{storage.EventServerDiskLow}}
		must(t, db.CreateChannel(t.Context(), ch, storage.ChannelSettings{"url": "https://x.example"}, 20, "", now))
		return ch.ID
	}
	ops := add("Ops")
	f.want(f.channels, "channel Ops unknown channel_unused")
	must(t, db.NoteChannelResult(t.Context(), ops, "", now))
	f.want(f.channels, "alerts ok channels_ok")

	// It fails since the first error, and is well after the next message.
	duty := add("On-call")
	for i := range 3 {
		must(t, db.NoteChannelResult(t.Context(), duty, "the receiver answered HTTP 502", now.Add(time.Duration(i)*time.Hour)))
	}
	if c := f.want(f.channels, "channel On-call problem channel_test_failed, alerts ok channels_rest_ok"); c.Since == nil || !c.Since.Equal(now) {
		t.Errorf("since %v, want %v", c.Since, now)
	}
	must(t, db.NoteChannelResult(t.Context(), duty, "Feishu refused the signature"+string(alerts.AdviceSigningKey), now.Add(3*time.Hour)))
	if c := f.want(f.channels, "channel On-call problem channel_test_failed, alerts ok channels_rest_ok"); c.Reason.Values["error"] != "Feishu refused the signature" || c.Fix.Code != "channel_signing_key" {
		t.Errorf("the reason has more than the cause: %+v, %+v", c.Reason, c.Fix)
	}
	must(t, db.NoteChannelResult(t.Context(), duty, "", now.Add(4*time.Hour)))
	f.want(f.channels, "alerts ok channels_ok")
	must(t, db.NoteChannelResult(t.Context(), duty, "the receiver answered HTTP 502", now.Add(5*time.Hour)))
	if c := f.want(f.channels, "channel On-call problem channel_test_failed, alerts ok channels_rest_ok"); c.Since == nil || !c.Since.Equal(now.Add(5*time.Hour)) {
		t.Errorf("fails again since %v", c.Since)
	}
}

// Two replicas: each tells the other of its disk.
func TestReplicaChecks(t *testing.T) {
	a := newStatus(t)
	a.replica = "platypus-0"
	b := &statusFixture{t: t, room: &fakeDisks{disks: slices.Clone(a.room.disks)}}
	b.statusChecks = new(*a.statusChecks)
	b.replica, b.disks = "platypus-1", b.room
	b.room.disks[0].Free = 12 << 30
	now := time.Now().UTC()
	a.now = func() time.Time { return now }
	b.now = a.now
	beat := func(id string, at time.Time) {
		must(t, a.db.Replicas().Heartbeat(t.Context(), storage.Replica{ID: id, StartedAt: now.Add(-time.Hour), HeartbeatAt: at}))
	}
	look := func(want string) []checks.Check {
		t.Helper()
		list := &checks.List{}
		a.addTo(list)
		rows := slices.DeleteFunc(list.Results(t.Context()), func(c checks.Check) bool {
			return !slices.Contains([]string{"disk", "replica", "replicas"}, c.Name)
		})
		if got := said(rows, nil); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
		return rows
	}
	tell := func() {
		own, err := b.disk(t.Context())
		must(t, err)
		b.share(t.Context(), own)
	}
	beat("platypus-0", now)
	beat("platypus-1", now)
	look("replicas problem replicas_no_leader, replica platypus-1 unknown replica_silent, disk ok disk_replicas_ok")

	_, _, err := a.db.Leases().TryAcquire(t.Context(), cluster.LeaderLease, "platypus-1/boot", 10*time.Second, now)
	must(t, err)
	tell()
	if v := look("replicas ok replicas_ok, disk ok disk_replicas_ok")[1].Reason.Values; v["count"] != 2 || v["replica"] != "platypus-1" || number(v["free_bytes"]) != 12<<30 {
		t.Errorf("%v", v)
	}
	b.room.disks[0].Level = datadisk.Critical
	tell()
	if c := look("disk /data problem disk_low_part, replicas ok replicas_ok, disk ok disk_replicas_ok")[0]; c.Replica != "platypus-1" {
		t.Errorf("%+v", c)
	}
	a.room.disks[0].Level = datadisk.Critical
	if rows := look("disk /data problem disk_low_part, disk /data problem disk_low_part, replicas ok replicas_ok"); rows[0].Replica != "platypus-0" {
		t.Errorf("%+v", rows)
	}
	a.replica, b.replica = b.replica, a.replica // the other one answers
	beat("platypus-0", now)
	tell()
	if rows := look("disk /data problem disk_low_part, disk /data problem disk_low_part, replicas ok replicas_ok"); rows[0].Replica != "platypus-0" {
		t.Errorf("another replica has another order: %+v", rows)
	}
	a.replica, b.replica = b.replica, a.replica
	a.room.disks[0].Level = datadisk.Enough
	tell()
	now = now.Add(10 * time.Minute) // both are gone but this one
	beat("platypus-0", now)
	look("replicas problem replicas_no_leader, replica platypus-1 warning replica_gone, disk ok disk_replicas_ok")
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestEveryAdviceForAChannelHasItsFix(t *testing.T) {
	for _, a := range alerts.Advices {
		if cause, advice := alerts.SplitAdvice("the cause" + string(a)); cause != "the cause" || advice != a {
			t.Errorf("%q is split in %q and %q", a, cause, advice)
		}
		if f := channelFixes[a]; f == nil || f.Code == "channel_failing" {
			t.Errorf("%q has no fix of its own", a)
		}
	}
}
