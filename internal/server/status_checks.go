package server

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/datadisk"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

const (
	// checksEvery is how often each server looks at itself when nobody asks.
	checksEvery = time.Minute
	// checksOld is when a replica that lives, but says nothing of itself, is
	// not known.
	checksOld = 3 * time.Minute
	// replicaGone is how long a heartbeat or a leader may be missing: more
	// than a restart of the database takes.
	replicaGone = 30 * time.Second
	// answerOld is when the last answer of GitHub is too old, which is asked
	// once a day.
	answerOld = 3 * 24 * time.Hour
	// certWarnBefore is for an operator's certificate; the server's own is
	// renewed certRenewBefore, so it is only told of when that fails.
	certWarnBefore    = 14 * 24 * time.Hour
	ownCertWarnBefore = 5 * 24 * time.Hour
	partsWithin       = 2 * time.Second
)

// statusChecks are the sources of Admin, Server status.
type statusChecks struct {
	cfg      *config.Options
	db       *storage.DB
	settings *settings.Registry
	probes   *ops.Probes
	disks    interface {
		All() (disks []datadisk.Disk, failed []string)
		Now() []datadisk.Disk
		Parts() []datadisk.Part
	}
	// cert is the certificate in use, nil with --listen-plain.
	cert func() *tls.Certificate
	// replica is the id of this one, "" without --cluster.
	replica string
	running string
	now     func() time.Time
}

// addTo adds them to list, which can have others.
func (s *statusChecks) addTo(list *checks.List) {
	list.Add("database", s.database)
	list.Add("files", s.files)
	list.Add("backup", s.backup)
	list.Add("alerts", s.channels)
	list.Add("security", s.security)
	list.AddOwn("disk", s.disk)
	list.AddOwn("certificate", s.certificate)
	if s.cfg.ObjectsBackend == objstore.BackendS3 {
		list.AddOwn("data_dir", s.dataDir)
	}
	if s.replica != "" {
		list.Add("replicas", s.replicas)
		list.Together = s.together
	}
}

// watch looks once a minute until ctx ends, and tells the other replicas.
func (s *statusChecks) watch(ctx context.Context, list *checks.List) {
	var share func(context.Context, []checks.Check)
	if s.replica != "" {
		share = s.share
	}
	list.Watch(ctx, checksEvery, share)
}

// share stores what this replica says of itself, for the others.
func (s *statusChecks) share(ctx context.Context, own []checks.Check) {
	raw, err := json.Marshal(own)
	if err == nil {
		err = s.db.Replicas().SetChecks(ctx, s.replica, string(raw), s.now())
	}
	if err != nil && ctx.Err() == nil && !storage.SaidOnce(err) {
		log.L.Warn("server.checks_not_shared", "error", err.Error())
	}
}

type values = map[string]any

func text(code string, v values) checks.Text { return checks.Text{Code: code, Values: v} }

func fix(code string, v values) *checks.Text { return &checks.Text{Code: code, Values: v} }

func (s *statusChecks) database(ctx context.Context) ([]checks.Check, error) {
	backend := "SQLite"
	if s.cfg.IsPostgres() {
		backend = "PostgreSQL"
	}
	c := checks.Check{Name: "database", State: checks.Problem}
	if s.probes.Run(ctx, "database").Status != ops.StatusOK {
		c.Reason, c.Fix = text("database_down", values{"backend": backend}), fix("database_down", nil)
		return []checks.Check{c}, nil
	}
	if s.probes.Run(ctx, "migrations").Status != ops.StatusOK {
		c.Reason, c.Fix = text("database_structure", nil), fix("database_structure", nil)
		return []checks.Check{c}, nil
	}
	if s.probes.Run(ctx, "database_writes").Status == ops.StatusOK {
		c.State, c.Reason = checks.OK, text("database_ok", values{"backend": backend})
		return []checks.Check{c}, nil
	}
	saving := s.db.Saving()
	if !saving.Since.IsZero() {
		c.Since = new(saving.Since.UTC())
	}
	switch saving.Problem {
	case storage.SaveDiskFull:
		c.Reason, c.Fix = text("database_full", nil), fix("database_full", nil)
		c.Cause = s.fullDisk("database")
	case storage.SaveReadOnly:
		c.Reason, c.Fix = text("database_read_only", nil), fix("database_read_only", nil)
	default:
		c.Reason, c.Fix = text("database_not_written", nil), fix("see_log", nil)
	}
	return []checks.Check{c}, nil
}

// fullDisk is the name of the check that says why what cannot be written, ""
// when the disk that holds it has enough room.
func (s *statusChecks) fullDisk(holds string) string {
	for _, d := range s.disks.Now() {
		if d.Level != datadisk.Enough && slices.Contains(d.Holds, holds) {
			return "disk"
		}
	}
	return ""
}

func (s *statusChecks) files(ctx context.Context) ([]checks.Check, error) {
	if s.cfg.ObjectsBackend != objstore.BackendS3 {
		return []checks.Check{s.folder(ctx, "files")}, nil
	}
	bucket := values{"bucket": s.cfg.ObjectsS3Bucket}
	if s.probes.Run(ctx, "objects").Status == ops.StatusOK {
		return []checks.Check{{Name: "files", State: checks.OK, Reason: text("files_s3_ok", bucket)}}, nil
	}
	return []checks.Check{{Name: "files", State: checks.Problem, Reason: text("files_s3_down", bucket), Fix: fix("files_s3_down", nil)}}, nil
}

// dataDir is only told of when it fails, as the files are in S3.
func (s *statusChecks) dataDir(ctx context.Context) ([]checks.Check, error) {
	if c := s.folder(ctx, "data_dir"); c.State != checks.OK {
		return []checks.Check{c}, nil
	}
	return nil, nil
}

func (s *statusChecks) folder(ctx context.Context, name string) checks.Check {
	path := values{"path": s.cfg.DataDir}
	c := checks.Check{Name: name, State: checks.Problem}
	switch res := s.probes.Run(ctx, "data_dir"); {
	case res.Status == ops.StatusOK:
		c.State, c.Reason = checks.OK, text("files_local_ok", path)
	case res.Error == ops.DataDirFull:
		c.Reason, c.Fix, c.Cause = text("files_full", path), fix("files_full", nil), s.fullDisk("data")
	default:
		c.Reason, c.Fix = text("files_not_writable", path), fix("files_not_writable", nil)
	}
	return c
}

func (s *statusChecks) disk(context.Context) ([]checks.Check, error) {
	disks, failed := s.disks.All()
	var rows []checks.Check
	for _, d := range disks {
		rows = append(rows, s.diskRow(d))
	}
	for i, dir := range failed {
		if !slices.ContainsFunc(failed[:i], func(up string) bool { return dir == up || strings.HasPrefix(dir, up+string(filepath.Separator)) }) {
			rows = append(rows, checks.Check{Name: "disk", About: dir, State: checks.Unknown, Reason: text("disk_unreadable", nil), Fix: fix("disk_unreadable", values{"path": dir})})
		}
	}
	return rows, nil
}

func (s *statusChecks) diskRow(d datadisk.Disk) checks.Check {
	c := checks.Check{Name: "disk", About: d.Path, State: checks.OK, Reason: text("disk_ok", values{"free_bytes": d.Free, "total_bytes": d.Total})}
	if d.Level == datadisk.Enough {
		return c
	}
	c.State, c.Reason.Code, c.Fix = checks.Warning, "disk_low", fix("disk", nil)
	if d.Level == datadisk.Critical {
		c.State = checks.Problem
	}
	if !slices.Contains(d.Holds, "data") {
		return c
	}
	part := s.largestPart()
	if part.Name == "" || part.Name == "other" {
		return c
	}
	c.Reason.Code = "disk_low_part"
	c.Reason.Values["largest_part"], c.Reason.Values["largest_bytes"] = part.Name, part.Bytes
	if part.Name == "recordings" {
		c.Fix, c.Link = fix("disk_recordings", nil), "/admin/settings"
	}
	return c
}

// largestPart is what takes the most room in the data directory. To add it up
// can take longer than the row can wait; a later look has it then.
func (s *statusChecks) largestPart() datadisk.Part {
	parts := make(chan []datadisk.Part, 1)
	go func() { parts <- s.disks.Parts() }()
	select {
	case p := <-parts:
		if len(p) > 0 {
			return p[0]
		}
	case <-time.After(partsWithin):
	}
	return datadisk.Part{}
}

func (s *statusChecks) backup(ctx context.Context) ([]checks.Check, error) {
	days := s.settings.BackupWarnDays()
	if days <= 0 {
		return nil, nil
	}
	c := checks.Check{Name: "backup", State: checks.OK, Link: "/admin/settings"}
	if s.cfg.IsPostgres() {
		c.State, c.Reason, c.Fix = checks.Unknown, text("backup_postgres", nil), fix("backup_postgres", nil)
		return []checks.Check{c}, nil
	}
	var last storage.LastBackup
	ok, err := s.db.State(ctx, storage.StateLastBackup, &last)
	if err != nil {
		return nil, err
	}
	since := last.At
	if ok {
		c.AsOf, c.Reason = last.At.UTC(), text("backup_ok", values{"size_bytes": last.Bytes})
	} else if since, err = s.db.InstalledAt(ctx); err != nil {
		return nil, err
	}
	due := since.Add(time.Duration(days) * 24 * time.Hour)
	switch {
	case s.now().After(due):
		c.State, c.Since, c.Fix = checks.Warning, new(due.UTC()), fix("backup", nil)
		c.Reason = text("backup_none", values{"count": days})
		if ok {
			c.Reason = text("backup_old", values{"count": days, "last_at": last.At.UTC()})
		}
	case !ok: // a new server
		return nil, nil
	}
	return []checks.Check{c}, nil
}

// channelFixes say what to do in the words of the web UI.
var channelFixes = map[alerts.Advice]*checks.Text{
	"":                      fix("channel_failing", nil),
	alerts.AdviceSigningKey: fix("channel_signing_key", nil),
	alerts.AdviceChat:       fix("channel_chat", nil),
	alerts.AdviceDeviceKey:  fix("channel_device_key", nil),
	alerts.AdviceKeyword:    fix("channel_keyword", nil),
	alerts.AdviceSettings:   fix("channel_settings", nil),
}

func (s *statusChecks) channels(ctx context.Context) ([]checks.Check, error) {
	all, err := s.db.Alerts().ChannelsHealth(ctx)
	if err != nil {
		return nil, err
	}
	var rows []checks.Check
	var newest int64
	well := 0
	for _, ch := range all {
		c := checks.Check{Name: "channel", About: ch.Name, Project: ch.ProjectID, Link: "/admin/channels"}
		if ch.ProjectID != "" {
			c.Link = "/projects/" + ch.ProjectSlug + "/alerts/channels"
		}
		switch {
		case ch.LastError != "":
			cause, advice := alerts.SplitAdvice(ch.LastError)
			c.State, c.Fix = checks.Problem, channelFixes[advice]
			c.Reason = text("channel_failing", values{"error": cause, "count": ch.Unsent})
			if ch.Unsent == 0 { // it was a test
				c.Reason.Code = "channel_test_failed"
			}
			if ch.FailingSince > 0 {
				c.Since = new(time.UnixMilli(ch.FailingSince).UTC())
			}
		case ch.LastOKAt == 0:
			c.State, c.Reason, c.Fix = checks.Unknown, text("channel_unused", nil), fix("channel_unused", nil)
		default:
			well, newest = well+1, max(newest, ch.LastOKAt)
			continue
		}
		rows = append(rows, c)
	}
	if well > 0 {
		c := checks.Check{Name: "alerts", State: checks.OK, Reason: text("channels_ok", values{"count": well}), AsOf: time.UnixMilli(newest).UTC()}
		if len(rows) > 0 {
			c.Reason.Code = "channels_rest_ok"
		}
		rows = append(rows, c)
	}
	return rows, nil
}

func (s *statusChecks) security(ctx context.Context) ([]checks.Check, error) {
	if !version.IsRelease(s.running) || s.cfg.ReleaseURL == "" || s.cfg.ReleaseURL == "off" || !s.settings.NewVersionNotice() {
		return nil, nil
	}
	var known storage.NewVersion
	if _, err := s.db.State(ctx, storage.StateNewVersion, &known); err != nil {
		return nil, err
	}
	c := checks.Check{Name: "security", State: checks.OK, Reason: text("security_ok", nil), AsOf: known.AnsweredAt.UTC()}
	switch {
	case known.SecureFrom != "" && version.OlderRelease(s.running, known.SecureFrom):
		c.State, c.Reason, c.Fix = checks.Warning, text("security_fix", values{"version": known.Version}), fix("security_fix", nil)
	case known.AnsweredAt.IsZero():
		c.State, c.Reason, c.Fix = checks.Unknown, text("security_unknown", nil), fix("security_unknown", nil)
		c.Link = "/admin/settings"
	case s.now().Sub(known.AnsweredAt) > answerOld:
		c.State, c.Reason, c.Fix = checks.Unknown, text("security_unknown_since", values{"answered_at": known.AnsweredAt.UTC()}), fix("security_unknown", nil)
		c.Link = "/admin/settings"
		c.AsOf = time.Time{}
	}
	return []checks.Check{c}, nil
}

func (s *statusChecks) certificate(context.Context) ([]checks.Check, error) {
	if s.cert == nil {
		return nil, nil
	}
	leaf := s.cert().Leaf
	if leaf == nil {
		return nil, errors.New("the certificate in use cannot be read")
	}
	ends := leaf.NotAfter.UTC()
	name := hostOf(s.cfg.ExternalAddr)
	if !autoIssued(leaf) && len(leaf.DNSNames) > 0 {
		name = leaf.DNSNames[0]
	}
	c := checks.Check{Name: "certificate", State: checks.OK, Reason: text("certificate_ok", values{"name": name, "ends_at": ends})}
	before, how := certWarnBefore, "certificate"
	if autoIssued(leaf) {
		before, how = ownCertWarnBefore, "certificate_own"
	}
	switch now := s.now(); {
	case !now.Before(ends):
		c.State, c.Reason.Code, c.Fix, c.Since = checks.Problem, "certificate_ended", fix(how, nil), &ends
	case ends.Sub(now) < before:
		c.State, c.Reason.Code, c.Fix = checks.Warning, "certificate_ends", fix(how, nil)
	}
	return []checks.Check{c}, nil
}

func (s *statusChecks) replicas(ctx context.Context) ([]checks.Check, error) {
	all, err := s.db.Replicas().All(ctx)
	if err != nil {
		return nil, err
	}
	now, live := s.now(), 0
	var rows []checks.Check
	for _, r := range all {
		if now.Sub(r.HeartbeatAt) < replicaGone {
			live++
			continue
		}
		rows = append(rows, checks.Check{
			Name: "replica", About: r.ID, State: checks.Warning, Since: new(r.HeartbeatAt.UTC()),
			Reason: text("replica_gone", nil), Fix: fix("replica_gone", nil),
		})
	}
	c := checks.Check{Name: "replicas", State: checks.OK}
	lease, err := s.db.Leases().Get(ctx, cluster.LeaderLease)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		c.State, c.Reason, c.Fix = checks.Problem, text("replicas_no_leader", nil), fix("replicas_no_leader", nil)
	case err != nil:
		return nil, err
	case now.Sub(lease.ExpiresAt) > replicaGone:
		c.State, c.Reason, c.Fix = checks.Problem, text("replicas_no_leader", nil), fix("replicas_no_leader", nil)
		c.Since = new(lease.ExpiresAt.UTC())
	default:
		leader, _, _ := strings.Cut(lease.Holder, "/")
		c.Reason = text("replicas_ok", values{"count": live, "leader": leader})
	}
	return append(rows, c), nil
}

// together adds what the other replicas said of themselves to own, and makes
// one row of those that are well.
func (s *statusChecks) together(ctx context.Context, own []checks.Check) ([]checks.Check, error) {
	all, err := s.db.Replicas().All(ctx)
	if err != nil {
		return nil, err
	}
	var rows []checks.Check
	add := func(id string, of []checks.Check) {
		for _, c := range of {
			c.Replica = id
			rows = append(rows, c)
		}
	}
	add(s.replica, own)
	now := s.now()
	for _, r := range all {
		if r.ID == s.replica || now.Sub(r.HeartbeatAt) >= replicaGone {
			continue
		}
		var of []checks.Check
		if now.Sub(time.UnixMilli(r.ChecksAt)) < checksOld && json.Unmarshal([]byte(r.Checks), &of) == nil {
			add(r.ID, of)
		} else if now.Sub(r.StartedAt) > checksOld {
			rows = append(rows, checks.Check{Name: "replica", About: r.ID, State: checks.Unknown, Reason: text("replica_silent", nil), Fix: fix("replica_silent", nil)})
		}
	}
	// Not this one first: each replica gives the same page.
	slices.SortStableFunc(rows, func(a, b checks.Check) int { return cmp.Compare(a.Replica, b.Replica) })
	return mergeWell(rows), nil
}

// mergeWell makes one row of the disks that have room, and one of the
// certificates: the one that ends first.
func mergeWell(rows []checks.Check) []checks.Check {
	var out, disks, certs []checks.Check
	notWell := map[string]bool{}
	for _, c := range rows {
		switch {
		case c.Name == "disk" && c.State == checks.OK:
			disks = append(disks, c)
		case c.Name == "certificate" && c.State == checks.OK:
			certs = append(certs, c)
		default:
			notWell[c.Replica] = notWell[c.Replica] || c.Name == "disk"
			out = append(out, c)
		}
	}
	disks = slices.DeleteFunc(disks, func(c checks.Check) bool { return notWell[c.Replica] })
	if len(disks) > 0 {
		least := slices.MinFunc(disks, func(a, b checks.Check) int {
			return cmp.Compare(number(a.Reason.Values["free_bytes"]), number(b.Reason.Values["free_bytes"]))
		})
		of := map[string]bool{}
		for _, c := range disks {
			of[c.Replica] = true
		}
		out = append(out, checks.Check{Name: "disk", State: checks.OK, AsOf: least.AsOf, Reason: text("disk_replicas_ok", values{
			"count": len(of), "replica": least.Replica, "free_bytes": least.Reason.Values["free_bytes"], "total_bytes": least.Reason.Values["total_bytes"],
		})})
	}
	if len(certs) > 0 {
		first := slices.MinFunc(certs, func(a, b checks.Check) int {
			return moment(a.Reason.Values["ends_at"]).Compare(moment(b.Reason.Values["ends_at"]))
		})
		first.Replica = ""
		out = append(out, first)
	}
	return out
}

// number and moment read values of a row that this server made, or that came
// as JSON.
func number(v any) float64 {
	switch n := v.(type) {
	case uint64:
		return float64(n)
	case float64:
		return n
	}
	return 0
}

func moment(v any) time.Time {
	switch at := v.(type) {
	case time.Time:
		return at
	case string:
		t, _ := time.Parse(time.RFC3339, at)
		return t
	}
	return time.Time{}
}
