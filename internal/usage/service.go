package usage

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Options are what a Service works with.
type Options struct {
	DB *storage.DB
	// Address is the website; the receiver is on a path below it. Empty: the
	// statistics are not offered.
	Address string
	// Mesh reports whether the mesh is on.
	Mesh func() bool
}

// Service makes the document.
type Service struct {
	db      *storage.DB
	address string
	mesh    func() bool
	now     func() time.Time
}

// New builds the service.
func New(o Options) *Service {
	return &Service{db: o.DB, address: o.Address, mesh: o.Mesh, now: time.Now}
}

// Statistics is what the settings page shows.
type Statistics struct {
	// Available: this build knows where to send to. If not, the rest is empty.
	Available bool `json:"available"`
	// Document is what would be sent now.
	Document *WeeklyDocument `json:"document,omitempty"`
	// Fields explain it.
	Fields []DocumentField `json:"fields,omitempty"`
	// KeepDays is how long the receiver keeps a document.
	KeepDays int `json:"keep_days"`
}

// DocumentField explains one field of the document.
type DocumentField struct {
	Name string    `json:"name"`
	What Bilingual `json:"what"`
	Why  Bilingual `json:"why"`
}

// Statistics describes the statistics of this server.
func (s *Service) Statistics(ctx context.Context) (*Statistics, error) {
	st := &Statistics{Available: s.address != "", KeepDays: KeepDays}
	if !st.Available {
		return st, nil
	}
	for _, f := range Fields {
		st.Fields = append(st.Fields, DocumentField{Name: f.Name, What: f.What, Why: f.Why})
	}
	var err error
	st.Document, err = s.document(ctx, "")
	return st, err
}
