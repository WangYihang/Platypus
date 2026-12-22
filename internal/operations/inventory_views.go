package operations

import (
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
	Severity    string `json:"severity"`
	Confidence  string `json:"confidence" jsonschema:"high: the host itself says so; medium: worked out; low: an assumed default."`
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
