package vulnerabilities

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"

	gocvss30 "github.com/pandatix/go-cvss/30"
	gocvss31 "github.com/pandatix/go-cvss/31"
	gocvss40 "github.com/pandatix/go-cvss/40"
	"github.com/ulikunitz/xz"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Entry is a vulnerability of a package in one release. The names are short as
// there are a million of Ubuntu's.
type Entry struct {
	ID string `json:"i"`
	// From is the first version that has it, empty for all before Fixed.
	From string `json:"a,omitempty"`
	// Fixed is the version that repairs it, empty when there is none yet. Red
	// Hat's family has one for each minor release or stream, with blanks between.
	Fixed string `json:"f,omitempty"`
	// Pro is the repair that needs a subscription to Ubuntu Pro.
	Pro      string `json:"p,omitempty"`
	Severity string `json:"s,omitempty"`
	// Since is when the server first knew of it, or of its repair; 0: from the
	// start.
	Since int64 `json:"n,omitempty"`
}

// Data has the vulnerabilities of a source by release and package.
type Data struct {
	source   *Source
	releases map[string]map[string][]packed
	// advisories are those of Debian, which have no severity: that is in the
	// record of the vulnerability.
	advisories map[string]map[string][]packed
	severity   map[string]string

	mu      sync.Mutex
	records int
	// distinct and places have each value that a packed refers to once.
	distinct []Entry
	places   map[Entry]uint32
}

// packed is an Entry in 8 bytes, as there are a million of Ubuntu's: where its
// ID is in distinct, and where all the rest.
type packed struct{ id, rest uint32 }

// debianCVE starts the records of Debian that are about one vulnerability. They
// cover the releases it still supports, and its advisories the older ones.
const debianCVE = "DEBIAN-CVE-"

// rejected starts the text of a CVE number that was taken back, such as one given
// twice.
const rejected = "Rejected reason:"

// maxRecord is more than any record has: that of a kernel in all of Ubuntu's
// flavours has about 2 MB.
const maxRecord = 64 << 20

// record is what is used of an OSV record.
type record struct {
	ID        string   `json:"id"`
	Withdrawn string   `json:"withdrawn"`
	Upstream  []string `json:"upstream"`
	Summary   string   `json:"summary"`
	Details   string   `json:"details"`
	Severity  []struct {
		Type  string `json:"type"`
		Score string `json:"score"`
	} `json:"severity"`
	Affected []struct {
		Package struct {
			Name      string `json:"name"`
			Ecosystem string `json:"ecosystem"`
		} `json:"package"`
		Ranges []struct {
			Events []event `json:"events"`
		} `json:"ranges"`
		Specific struct {
			Urgency string `json:"urgency"`
		} `json:"ecosystem_specific"`
	} `json:"affected"`
}

type event struct {
	Introduced string `json:"introduced"`
	Fixed      string `json:"fixed"`
}

// found is an entry with where it belongs.
type found struct {
	Entry
	release, pkg string
}

// buffers are for records, of which there are tens of thousands.
var buffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// Read reads the file of a source, as downloaded, and keeps the releases that
// wanted says.
func (s *Source) Read(ctx context.Context, file string, wanted func(release string) bool) (*Data, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	records := make(chan *bytes.Buffer)
	var walk error
	go func() {
		defer close(records)
		walk = s.records(ctx, file, records)
	}()
	d := &Data{
		source: s, places: map[Entry]uint32{}, severity: map[string]string{},
		releases: map[string]map[string][]packed{}, advisories: map[string]map[string][]packed{},
	}
	var wg sync.WaitGroup
	var once sync.Once
	var bad error
	for range max(1, runtime.GOMAXPROCS(0)/2) {
		wg.Go(func() {
			for data := range records {
				if err := d.parse(data, wanted); err != nil {
					once.Do(func() { bad = err; cancel() })
				}
			}
		})
	}
	wg.Wait()
	if err := errors.Join(bad, walk); err != nil {
		return nil, fmt.Errorf("read the vulnerabilities of %s: %w", s.Name, err)
	}
	if d.records == 0 {
		return nil, fmt.Errorf("the file has no vulnerabilities of %s", s.Name)
	}
	d.useAdvisories()
	return d, nil
}

// records sends the records that count to out.
func (s *Source) records(ctx context.Context, file string, out chan<- *bytes.Buffer) error {
	return walkArchive(file, func(name string, read func(*bytes.Buffer) error) error {
		if !slices.ContainsFunc(s.ids, func(id string) bool { return strings.HasPrefix(path.Base(name), id) }) {
			return nil
		}
		data := buffers.Get().(*bytes.Buffer) //nolint:forcetypeassert // it has only these
		data.Reset()
		if err := read(data); err != nil {
			return err
		}
		select {
		case out <- data:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
}

func (d *Data) parse(data *bytes.Buffer, wanted func(string) bool) error {
	defer buffers.Put(data)
	var r record
	if err := json.Unmarshal(data.Bytes(), &r); err != nil {
		return err
	}
	if r.Withdrawn == "" {
		d.add(&r, wanted)
	}
	return nil
}

// walkArchive calls each with every file of a .zip or .tar.xz.
func walkArchive(file string, each func(name string, read func(*bytes.Buffer) error) error) error {
	f, err := os.Open(file) //nolint:gosec // G304: a file that the server itself wrote
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	magic := make([]byte, 6)
	if _, err := io.ReadFull(f, magic); err != nil {
		return errors.New("neither a .zip nor a .tar.xz file")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	switch {
	case bytes.HasPrefix(magic, []byte("PK")):
		info, err := f.Stat()
		if err != nil {
			return err
		}
		return walkZip(f, info.Size(), each)
	case bytes.Equal(magic, []byte("\xfd7zXZ\x00")):
		return walkTarXZ(f, each)
	}
	return errors.New("neither a .zip nor a .tar.xz file")
}

func walkZip(f io.ReaderAt, size int64, each func(name string, read func(*bytes.Buffer) error) error) error {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return err
	}
	for _, e := range z.File {
		if err := each(e.Name, func(to *bytes.Buffer) error {
			r, err := e.Open()
			if err != nil {
				return err
			}
			defer func() { _ = r.Close() }()
			return readRecord(to, r)
		}); err != nil {
			return err
		}
	}
	return nil
}

func walkTarXZ(f io.Reader, each func(name string, read func(*bytes.Buffer) error) error) error {
	x, err := xz.NewReader(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return err
	}
	t := tar.NewReader(x)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if err := each(h.Name, func(to *bytes.Buffer) error { return readRecord(to, t) }); err != nil {
			return err
		}
	}
}

func readRecord(to *bytes.Buffer, r io.Reader) error {
	n, err := to.ReadFrom(io.LimitReader(r, maxRecord+1))
	if n > maxRecord {
		return errors.New("a record is too large")
	}
	return err
}

func (d *Data) add(r *record, wanted func(string) bool) {
	entries := d.source.entries(r, wanted)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.records++
	if strings.HasPrefix(r.Details, rejected) {
		return
	}
	to := d.releases
	if d.source.ID == "debian" {
		if id, ok := strings.CutPrefix(r.ID, "DEBIAN-"); ok {
			d.severity[id] = r.severity()
		} else {
			to = d.advisories
		}
	}
	for _, e := range entries {
		if to[e.release] == nil {
			to[e.release] = map[string][]packed{}
		}
		to[e.release][e.pkg] = append(to[e.release][e.pkg], d.pack(e.Entry))
	}
}

func (d *Data) pack(e Entry) packed {
	id := d.place(Entry{ID: e.ID})
	e.ID = ""
	return packed{id: id, rest: d.place(e)}
}

func (d *Data) place(e Entry) uint32 {
	at, ok := d.places[e]
	if !ok {
		at = uint32(len(d.distinct)) //nolint:gosec // G115: far fewer
		d.distinct = append(d.distinct, e)
		d.places[e] = at
	}
	return at
}

func (d *Data) unpack(p packed) Entry {
	e := d.distinct[p.rest]
	e.ID = d.distinct[p.id].ID
	return e
}

// useAdvisories takes those of the releases that Debian no longer supports: of
// the others its records say all there is.
func (d *Data) useAdvisories() {
	for release, packages := range d.advisories {
		if d.releases[release] != nil {
			continue
		}
		for _, entries := range packages {
			for i := range entries {
				e := d.unpack(entries[i])
				e.Severity = d.severity[e.ID]
				entries[i] = d.pack(e)
			}
		}
		d.releases[release] = packages
	}
	d.advisories = nil
}

// Entries has one for each vulnerability of a package.
func (d *Data) Entries(release, pkg string) []Entry {
	var out []Entry
	all := slices.Clone(d.releases[release][pkg])
	slices.SortFunc(all, func(a, b packed) int { return strings.Compare(d.distinct[a.id].ID, d.distinct[b.id].ID) })
	for _, p := range all {
		e := d.unpack(p)
		if n := len(out); n > 0 && out[n-1].ID == e.ID {
			out[n-1].join(&e, d.source)
		} else {
			out = append(out, e)
		}
	}
	return out
}

// join adds what another record says of the same: Ubuntu Pro has its own, and
// there can be several advisories. The order of the two must not matter.
func (e *Entry) join(o *Entry, s *Source) {
	switch {
	case o.Pro != "":
		e.Pro = o.Pro
	case e.Pro != "":
		pro := e.Pro
		*e = *o
		e.Pro = pro
	case s.rpm:
		if fixes := strings.Fields(e.Fixed); !slices.Contains(fixes, o.Fixed) {
			fixes = append(fixes, o.Fixed)
			slices.SortFunc(fixes, func(a, b string) int { return cmp.Or(s.compare(a, b), strings.Compare(a, b)) })
			e.Fixed = strings.Join(fixes, " ")
		}
		// An advisory is rated by the worst that it repairs.
		if storage.CompareSeverity(o.Severity, e.Severity) > 0 {
			e.Severity = o.Severity
		}
	case e.Fixed == "" || o.Fixed != "" && s.compare(o.Fixed, e.Fixed) < 0:
		// The first repair counts.
		e.Fixed, e.From = o.Fixed, o.From
	}
}

// entries are what r says of the releases that are wanted.
func (s *Source) entries(r *record, wanted func(string) bool) []found {
	var out []found
	severity := r.severity()
	for i := range r.Affected {
		a := &r.Affected[i]
		m := s.ecosystem.FindStringSubmatch(a.Package.Ecosystem)
		// Debian calls unimportant what is not in the packages as they are built, or
		// is no security problem.
		if m == nil || !wanted(m[1]) || a.Specific.Urgency == "unimportant" {
			continue
		}
		for _, rng := range a.Ranges {
			e, ok := s.entry(rng.Events, strings.HasPrefix(a.Package.Ecosystem, "Ubuntu:Pro:"))
			if !ok {
				continue
			}
			e.Severity = severity
			for _, id := range r.vulnerabilities() {
				e.ID = id
				out = append(out, found{release: m[1], pkg: a.Package.Name, Entry: e})
			}
		}
	}
	return out
}

// entry is what a range says, false when it is without the repair that needs Ubuntu
// Pro.
func (s *Source) entry(events []event, pro bool) (e Entry, ok bool) {
	for _, ev := range events {
		if ev.Introduced != "" && ev.Introduced != "0" {
			e.From = ev.Introduced
		}
		if ev.Fixed != "" && (e.Fixed == "" || s.compare(ev.Fixed, e.Fixed) < 0) {
			e.Fixed = ev.Fixed
		}
	}
	if pro {
		e.Pro, e.Fixed = e.Fixed, ""
		return e, e.Pro != ""
	}
	return e, true
}

// vulnerabilities are the CVE numbers of r. One without is no security matter,
// such as new time zones, but Ubuntu's are always about one.
func (r *record) vulnerabilities() []string {
	var out []string
	for _, id := range r.Upstream {
		if strings.HasPrefix(id, "CVE-") && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// ratings are the words of the distributions.
var ratings = map[string]string{
	"critical": storage.SeverityCritical, "important": storage.SeverityHigh, "high": storage.SeverityHigh,
	"moderate": storage.SeverityMedium, "medium": storage.SeverityMedium, "low": storage.SeverityLow, "negligible": storage.SeverityLow,
}

// severity is what the distribution says, or else follows from the CVSS score.
// Empty: not known.
func (r *record) severity() string {
	word, _, _ := strings.Cut(r.Summary, ":")
	if s := ratings[strings.ToLower(word)]; s != "" {
		return s
	}
	scores := map[string]string{}
	for _, s := range r.Severity {
		scores[s.Type] = s.Score
	}
	if s := ratings[scores["Ubuntu"]]; s != "" {
		return s
	}
	if s := rateCVSS3(scores["CVSS_V3"]); s != "" {
		return s
	}
	if v, err := gocvss40.ParseVector(scores["CVSS_V4"]); err == nil {
		word, _ := gocvss40.Rating(v.Score())
		return ratings[strings.ToLower(word)]
	}
	return ""
}

func rateCVSS3(vector string) string {
	score := 0.0
	if v, err := gocvss31.ParseVector(vector); err == nil {
		score = v.BaseScore()
	} else if v, err := gocvss30.ParseVector(vector); err == nil {
		score = v.BaseScore()
	}
	word, _ := gocvss31.Rating(score)
	return ratings[strings.ToLower(word)]
}
