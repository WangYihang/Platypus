package hostaudit

// Audit is the head of one host's collection of a kind whose items are kept
// apart in storage's host_audit_items.
type Audit struct {
	Coverage
	RulesVersion int `json:"rules_version"`
	ItemsTotal   int `json:"items_total"`
	// Types counts the items by type.
	Types map[string]int `json:"types"`
	// Users the items belong to, in name order, the first ones.
	Users []string `json:"users"`
	// Counts is what the collector left out on purpose.
	Counts map[string]int64 `json:"counts"`
	// ItemsDigest covers the items, so a changed one changes the
	// snapshot's content hash.
	ItemsDigest string `json:"items_digest"`
	// OwnersMissing: the agent does not report who owns a file, so the
	// rules about owners found nothing.
	OwnersMissing bool `json:"owners_missing,omitempty"`
}
