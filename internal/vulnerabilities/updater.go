package vulnerabilities

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// downloadEvery is how old a file may get, retryAfter when a download that
	// failed is tried again.
	downloadEvery = 24 * time.Hour
	retryAfter    = time.Hour
	// maxDownload is ten times the largest file.
	maxDownload = 1 << 30
	// rulesVersion changes when the same data and packages can give other results.
	rulesVersion = 1

	downloadFailed = "download: "

	// downloaded is apart from the copied files, as it is deleted with the results.
	downloaded = "downloaded"
)

// Settings turn the comparison on.
type Settings interface {
	VulnerabilitiesEnabled() bool
	// VulnerabilitiesDownload: else only files that somebody copied are read.
	VulnerabilitiesDownload() bool
}

// Updater keeps what is known of the distributions up to date, and compares the
// stored packages of the hosts with it. It runs on the leader replica.
type Updater struct {
	repo     *storage.VulnerabilitiesRepo
	lists    *storage.HostListRepo
	settings Settings
	client   *http.Client
	// dir has the files that somebody copied, and the directory downloaded.
	dir    string
	logger *slog.Logger
	now    func() time.Time
}

// NewUpdater builds an updater whose files are in dir.
func NewUpdater(db *storage.DB, settings Settings, client *http.Client, dir string, logger *slog.Logger) *Updater {
	if logger == nil {
		logger = slog.Default()
	}
	return &Updater{
		repo: db.Vulnerabilities(), lists: db.HostLists(), settings: settings, client: client, dir: dir,
		logger: logger.With(slog.String("component", "vulnerabilities")), now: time.Now,
	}
}

// Run looks every minute for something to do.
func (u *Updater) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := u.Sweep(ctx); err != nil && ctx.Err() == nil {
			u.logger.Warn("vulnerabilities not compared", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep reads the files that are new and compares every host whose packages, or
// what is known of them, changed. When it is turned off it deletes the results and
// what it downloaded.
func (u *Updater) Sweep(ctx context.Context) error {
	sources, err := u.repo.Sources(ctx)
	if err != nil {
		return err
	}
	if !u.settings.VulnerabilitiesEnabled() {
		if len(sources) > 0 {
			err = u.repo.TurnOff(ctx)
		}
		// Even without results: this server may have become the leader only now.
		return errors.Join(err, os.RemoveAll(filepath.Join(u.dir, downloaded)))
	}
	if err := u.repo.EndWaits(ctx); err != nil {
		return err
	}
	hosts, err := u.repo.ComparedHosts(ctx)
	if err != nil {
		return err
	}
	for _, s := range Sources {
		releases := releasesOf(hosts, s)
		if len(releases) == 0 {
			continue
		}
		stored := sources[s.ID]
		if stored == nil {
			stored = &storage.VulnerabilitySource{ID: s.ID}
			sources[s.ID] = stored
		}
		if err := u.update(ctx, s, stored, releases); err != nil {
			return err
		}
	}
	return u.compare(ctx, hosts, sources)
}

// File is the name of a source's file in the directory.
func (s *Source) File() string {
	_, ext, _ := strings.Cut(path.Base(s.URL), ".")
	return s.ID + "." + ext
}

// file is the one to read: with downloads the downloaded one, else the copied one,
// and the other when that is not there.
func (u *Updater) file(s *Source) string {
	first, second := filepath.Join(u.dir, s.File()), filepath.Join(u.dir, downloaded, s.File())
	if u.settings.VulnerabilitiesDownload() {
		first, second = second, first
	}
	if _, err := os.Stat(first); err != nil {
		if _, err := os.Stat(second); err == nil {
			return second
		}
	}
	return first
}

// update downloads the file when that is due and reads one that is new. What
// fails is stored with the source; the error is that of the database.
func (u *Updater) update(ctx context.Context, s *Source, stored *storage.VulnerabilitySource, releases []string) error {
	was := *stored
	switch {
	case !u.settings.VulnerabilitiesDownload():
		if strings.HasPrefix(stored.Error, downloadFailed) {
			stored.Error = ""
		}
	case u.due(stored):
		err := u.download(ctx, s, stored)
		stored.CheckedAt, stored.Error = u.now().Unix(), ""
		if err != nil {
			stored.Error = downloadFailed + err.Error()
		}
	}
	file := u.file(s)
	if info, err := os.Stat(file); err != nil {
		stored.Error = cmp.Or(stored.Error, "the file "+s.File()+" is missing")
	} else if err := u.read(ctx, s, stored, file, fileKey(info), releases); err != nil {
		return err
	}
	if ctx.Err() != nil || stored.CheckedAt == was.CheckedAt && stored.Error == was.Error && stored.File == was.File && slices.Equal(stored.Releases, was.Releases) {
		return ctx.Err()
	}
	if stored.Error != "" && stored.Error != was.Error {
		u.logger.Warn("vulnerabilities not updated", slog.String("source", s.ID), slog.String("error", stored.Error))
	}
	return u.repo.SaveSource(ctx, stored)
}

// releasesOf are the releases of s that hosts have.
func releasesOf(hosts []storage.ComparedHost, s *Source) []string {
	var out []string
	for _, h := range hosts {
		if of, r := ReleaseOf(h.Platform, h.Version); of == s && !h.Off {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (u *Updater) due(stored *storage.VulnerabilitySource) bool {
	every := downloadEvery
	if stored.Error != "" {
		every = retryAfter
	}
	return u.now().Sub(time.Unix(stored.CheckedAt, 0)) >= every
}

func fileKey(info fs.FileInfo) string {
	return fmt.Sprintf("%d %d", info.Size(), info.ModTime().UnixNano())
}

// download gets the file, unless it is still the one that is there.
func (u *Updater) download(ctx context.Context, s *Source, stored *storage.VulnerabilitySource) error {
	dir := filepath.Join(u.dir, downloaded)
	file := filepath.Join(dir, s.File())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return err
	}
	if _, err := os.Stat(file); err == nil && stored.ETag != "" {
		req.Header.Set("If-None-Match", stored.ETag)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	part, err := os.CreateTemp(dir, s.ID+".*.part")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(part.Name()) }()
	n, err := io.Copy(part, io.LimitReader(resp.Body, maxDownload+1))
	if err := errors.Join(err, part.Close()); err != nil {
		return err
	}
	if n > maxDownload {
		return errors.New("the file is too large")
	}
	if err := os.Rename(part.Name(), file); err != nil {
		return err
	}
	stored.ETag = resp.Header.Get("ETag")
	return nil
}

// read reads the file unless it did so before, for these releases too.
func (u *Updater) read(ctx context.Context, s *Source, stored *storage.VulnerabilitySource, file, key string, releases []string) error {
	if stored.File == key && !slices.ContainsFunc(releases, func(r string) bool { return !slices.Contains(stored.Releases, r) }) {
		return nil
	}
	start := u.now()
	// Ubuntu's would take twice the memory otherwise, which small servers lack.
	// All of it is free afterwards, and not needed again for a day.
	defer debug.FreeOSMemory()
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	data, err := s.Read(ctx, file, func(r string) bool { return slices.Contains(releases, r) })
	stored.File, stored.Releases = key, releases
	if err != nil {
		stored.Error = err.Error()
		return nil
	}
	for name := range data.releases {
		if err := u.save(ctx, data, name, start.Unix()); err != nil {
			return err
		}
	}
	stored.ImportedAt, stored.Error = start.Unix(), ""
	u.logger.Info("vulnerabilities read", slog.String("source", s.ID), slog.Any("releases", releases), slog.Duration("took", u.now().Sub(start)))
	return nil
}

// save stores what is known of a release, with when each became known.
func (u *Updater) save(ctx context.Context, data *Data, name string, now int64) error {
	source := data.source.ID
	before, err := u.repo.HasData(ctx, source, name)
	if err != nil {
		return err
	}
	return u.repo.ReplaceData(ctx, source, name, slices.Sorted(maps.Keys(data.releases[name])), func(pkg string, stored []byte) ([]byte, error) {
		entries := data.Entries(name, pkg)
		if before {
			var old []Entry
			if stored != nil {
				if err := json.Unmarshal(stored, &old); err != nil {
					return nil, fmt.Errorf("stored vulnerabilities of %s: %w", pkg, err)
				}
			}
			since(entries, old, now)
		}
		return json.Marshal(entries)
	})
}

// since sets when each became known, or got a repair.
func since(entries, old []Entry, now int64) {
	known := make(map[string]*Entry, len(old))
	for i := range old {
		known[old[i].ID] = &old[i]
	}
	for i := range entries {
		e := &entries[i]
		if was := known[e.ID]; was != nil && (was.Fixed != "") == (e.Fixed != "") {
			e.Since = was.Since
		} else {
			e.Since = now
		}
	}
}

// comparison is what one sweep has read so far.
type comparison struct {
	*Updater
	sources map[string]*storage.VulnerabilitySource
	// last is the release of the host before: the hosts of one follow each other,
	// so only its data is in memory.
	last *releaseData
}

// releaseData is a release with the packages that were asked for.
type releaseData struct {
	release
	loaded map[string][]Entry
	there  bool
}

func (u *Updater) compare(ctx context.Context, hosts []storage.ComparedHost, sources map[string]*storage.VulnerabilitySource) error {
	c := &comparison{Updater: u, sources: sources}
	release := func(h storage.ComparedHost) string {
		s, name := ReleaseOf(h.Platform, h.Version)
		if s == nil {
			return ""
		}
		return s.ID + " " + name
	}
	slices.SortStableFunc(hosts, func(a, b storage.ComparedHost) int { return strings.Compare(release(a), release(b)) })
	start, n := u.now(), 0
	for i := range hosts {
		changed, err := c.host(ctx, &hosts[i])
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			// One host must not keep the others from their turn.
			u.logger.Warn("host not compared", slog.String("host_id", hosts[i].HostID), slog.String("error", err.Error()))
		}
		if changed {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	debug.FreeOSMemory()
	u.logger.Info("hosts compared", slog.Int("hosts", n), slog.Duration("took", u.now().Sub(start)))
	return u.repo.DeleteUnused(ctx)
}

// host compares a host, unless it was with the same before.
func (c *comparison) host(ctx context.Context, h *storage.ComparedHost) (changed bool, err error) {
	s, name := ReleaseOf(h.Platform, h.Version)
	check := &storage.VulnerabilityCheck{HostID: h.HostID, ProjectID: h.ProjectID, State: storage.VulnerabilitiesNoData, JudgedAt: c.now().Unix()}
	var data *releaseData
	switch {
	case h.Off:
		check.State = storage.VulnerabilitiesOff
	case s != nil:
		if data, err = c.release(ctx, s, name); err != nil {
			return false, err
		}
		check.State = storage.VulnerabilitiesNotLoaded
		if data.there {
			check.State = storage.VulnerabilitiesCompared
		} else if c.sources[s.ID].ImportedAt > 0 {
			check.State = storage.VulnerabilitiesNoData
		}
	}
	check.Basis = check.State
	if check.State == storage.VulnerabilitiesCompared {
		if h.List == "" {
			return false, nil
		}
		check.Basis = fmt.Sprintf("%d %s %s %d %s", rulesVersion, s.ID, name, c.sources[s.ID].ImportedAt, h.List)
	}
	if check.Basis == h.Basis {
		return false, nil
	}
	var found []*storage.VulnerablePackage
	if check.State == storage.VulnerabilitiesCompared {
		if found, err = c.packages(ctx, data, check); err != nil {
			return false, err
		}
	}
	return true, c.repo.SaveHost(ctx, check, found)
}

// release returns the data of a release, which it reads as it is asked for.
func (c *comparison) release(ctx context.Context, s *Source, name string) (*releaseData, error) {
	if d := c.last; d != nil && d.Source == s && d.name == name {
		return d, nil
	}
	there, err := c.repo.HasData(ctx, s.ID, name)
	if err != nil {
		return nil, err
	}
	d := &releaseData{there: there, loaded: map[string][]Entry{}}
	d.release = release{Source: s, name: name, known: map[string]*storage.VulnerablePackage{}, entries: func(p string) []Entry { return d.loaded[p] }}
	c.last = d
	return d, nil
}

// packages compares the stored packages of a host.
func (c *comparison) packages(ctx context.Context, d *releaseData, check *storage.VulnerabilityCheck) ([]*storage.VulnerablePackage, error) {
	list, err := c.installed(ctx, check.HostID)
	if err != nil {
		return nil, err
	}
	versions, unknown := d.judged(list.Items)
	if err := c.load(ctx, d, versions); err != nil {
		return nil, err
	}
	// A list that was cut says how many there are.
	check.Packages = max(len(list.Items), list.Total)
	check.Unknown = unknown + check.Packages - len(list.Items)
	if d.source && !slices.ContainsFunc(list.Items, func(p Package) bool { return p.Source != "" }) {
		check.State = storage.VulnerabilitiesOldPlugin
	}
	return d.match(versions), nil
}

type packageList struct {
	Total int       `json:"total"`
	Items []Package `json:"items"`
}

// installed is the stored list of a host.
func (u *Updater) installed(ctx context.Context, hostID string) (*packageList, error) {
	snap, err := u.lists.Get(ctx, storage.HostListPackages, hostID)
	if err != nil {
		return nil, err
	}
	var list packageList
	if err := json.Unmarshal(snap.Payload, &list); err != nil {
		return nil, fmt.Errorf("stored packages: %w", err)
	}
	return &list, nil
}

// load reads what is known of the packages that no host before had.
func (c *comparison) load(ctx context.Context, d *releaseData, list []judged) error {
	var names []string
	for _, p := range list {
		if _, there := d.loaded[p.lookup]; !there {
			d.loaded[p.lookup] = nil
			names = append(names, p.lookup)
		}
	}
	if len(names) == 0 {
		return nil
	}
	found, err := c.repo.Data(ctx, d.ID, d.name, names)
	if err != nil {
		for _, name := range names {
			delete(d.loaded, name)
		}
		return err
	}
	for name, raw := range found {
		var entries []Entry
		if err := json.Unmarshal(raw, &entries); err != nil {
			return fmt.Errorf("stored vulnerabilities of %s: %w", name, err)
		}
		d.loaded[name] = entries
	}
	return nil
}
