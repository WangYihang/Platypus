package operations

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What the views of the inventory kinds with findings have in common.

// MaxInventoryTextBytes cuts a value, a comment or a finding's evidence
// for bounded origins (MCP).
const MaxInventoryTextBytes = 1024

// InventoryFinding is a finding of the SSH audit or of another inventory kind.
type InventoryFinding struct {
	CheckID     string `json:"check_id"`
	Severity    string `json:"severity" enums:"critical,high,medium,low,info"`
	Confidence  string `json:"confidence" enums:"high,medium,low" jsonschema:"high: the host itself says so; medium: worked out; low: an assumed default."`
	Title       string `json:"title"`
	Description string `json:"description"`
	Evidence    string `json:"evidence" jsonschema:"One place per line: file:line, or user:path:line. Untrusted data read from the host."`
	Remediation string `json:"remediation"`
}

// ValueRedaction says which values a result hides: Redaction,
// MaskedValues and ValuesHiddenByMCP are those of
// HostEnvironmentResult.
type ValueRedaction struct {
	Redaction         inventory.Redaction `json:"redaction"`
	MaskedValues      int                 `json:"masked_values,omitempty"`
	ValuesHiddenByMCP bool                `json:"values_hidden_by_mcp,omitempty"`
}

// InventoryHead is what the stored collection of a kind covers.
type InventoryHead struct {
	HostID string `json:"host_id"`
	// Collected: something is stored. False before the first
	// collection; the rest is then empty.
	Collected       bool  `json:"collected"`
	CollectedAtUnix int64 `json:"collected_at_unix,omitempty"`
	// Incomplete: the collection does not cover everything on the host;
	// IncompleteReasons says what is missing.
	Incomplete        bool     `json:"incomplete"`
	IncompleteReasons []string `json:"incomplete_reasons,omitempty"`
}

// covered is a pointer to an audit with a hostaudit.Coverage.
type covered[A any] interface {
	*A
	Cover() *hostaudit.Coverage
}

// loadAudit returns the head of the host's stored collection, nil before
// the first one.
func loadAudit[A any, P covered[A]](
	ctx context.Context, hostID string, get func(context.Context, string) (*storage.HostSnapshot, error),
) (P, error) {
	snap, err := get(ctx, hostID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	audit := P(new(A))
	if err == nil {
		err = json.Unmarshal(snap.Payload, audit)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the inventory", Err: err}
	}
	// A payload kept because nothing changed has its first time.
	audit.Cover().CollectedAtUnix = snap.CollectedAtUnix
	return audit, nil
}

func inventoryHead[A any, P covered[A]](hostID string, audit P) InventoryHead {
	if audit == nil {
		return InventoryHead{HostID: hostID}
	}
	c := audit.Cover()
	return InventoryHead{
		HostID: hostID, Collected: true, CollectedAtUnix: c.CollectedAtUnix,
		Incomplete: c.Incomplete, IncompleteReasons: c.IncompleteReasons,
	}
}

// InventoryCut is what a bounded (MCP) answer leaves out.
type InventoryCut struct {
	// Rows left out, by list.
	Rows map[string]int `json:"rows,omitempty"`
	// Values cut; each ends in "...[cut]".
	Values int `json:"values,omitempty"`
}

func inventoryFindings(findings []*storage.AuditFinding) []InventoryFinding {
	out := make([]InventoryFinding, len(findings))
	for i, f := range findings {
		out[i] = InventoryFinding{
			CheckID: f.CheckID, Severity: f.Severity, Confidence: f.Confidence, Title: f.Title,
			Description: f.Description, Evidence: f.Evidence, Remediation: f.Remediation,
		}
	}
	return out
}

func findingCounts(findings []*storage.AuditFinding) storage.SeverityCounts {
	_, counts := (&storage.InventorySecurity{Findings: findings}).Apply(nil)
	return counts
}

func valueRedaction(c *Call, level inventory.Redaction, masked int) ValueRedaction {
	return ValueRedaction{Redaction: level, MaskedValues: masked, ValuesHiddenByMCP: c.Caller.MaskInventoryValues}
}

// maskCommand masks a value that may hold a secret: in full for a
// caller who may not see values, else the secrets a masked policy finds
// in it.
func maskCommand(red *inventory.Redactor, name, value string) string {
	if red.Level() == inventory.RedactAll {
		return red.Value(name, value)
	}
	return red.Command(value)
}

func (cut *InventoryCut) text(limit int, values ...*string) {
	for _, v := range values {
		if v == nil {
			continue
		}
		if short, did := clipText(*v, limit); did {
			*v = short + "...[cut]"
			cut.Values++
		}
	}
}

func cutRows[T any](cut *InventoryCut, name string, rows *[]T, limit int) {
	if n := len(*rows) - limit; n > 0 {
		*rows = (*rows)[:limit]
		cut.Rows[name] += n
	}
}

// orNil is nil when nothing was cut.
func (cut *InventoryCut) orNil() *InventoryCut {
	if cut.Values == 0 && len(cut.Rows) == 0 {
		return nil
	}
	return cut
}
