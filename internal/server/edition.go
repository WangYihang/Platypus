package server

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// Edition is what a program has besides the open edition, whose Edition is the
// zero value. Its code lives elsewhere, in a module below
// github.com/WangYihang/Platypus/ so that it may use these packages, and its
// main gives the value to internal/cmd/server.MainOf.
type Edition struct {
	Schema *storage.EditionSchema
	// Options are the settings and commands, in the way of config.Options.
	Options EditionOptions
	// Command runs a command of Options with the settings of the server, which
	// are resolved and checked. It returns the exit code.
	Command func(cfg *config.Options, command string) int
	// Start is called once the routes of the open edition are there, and
	// before any work of the leader begins. An error ends the program.
	Start func(Host) error
	// Restored: see backup.RestoredEdition.
	Restored func(context.Context, *storage.DB) error
}

// EditionOptions is a pointer to a struct with the tags that the fields of
// config.Options have, and with commands.
type EditionOptions interface {
	// Resolve reads the secrets that are in files, as config.Options.Resolve.
	Resolve() error
	// Check says what is wrong, before the server starts.
	Check() error
}

// Host is the server that starts, as an edition sees it.
type Host struct {
	// Context ends with the server.
	Context context.Context
	Config  *config.Options
	DB      *storage.DB
	// Routes takes more routes, below /api/v1/. RBAC has the middleware for
	// who is signed in and, for operations.Define, the service that checks what
	// they may do: a route that does not go through an operation is open to all.
	Routes *gin.Engine
	RBAC   *api.RBAC
	// Leader adds work that one replica does at a time, until its context ends.
	Leader func(name string, run func(context.Context))
	// Metrics adds to /metrics.
	Metrics func(...prometheus.Collector)
}

var (
	edition Edition
	// editionMetrics are those that Host.Metrics got since the last Start.
	editionMetrics []prometheus.Collector
)

// startEdition calls Start, if there is one.
func startEdition(h Host) error {
	editionMetrics = nil
	if edition.Start == nil {
		return nil
	}
	h.Metrics = func(more ...prometheus.Collector) { editionMetrics = append(editionMetrics, more...) }
	return edition.Start(h)
}

// UseEdition sets the edition of this program. It is called once, before
// anything else.
func UseEdition(e Edition) {
	edition = e
	storage.UseEdition(e.Schema)
	backup.RestoredEdition = e.Restored
}
