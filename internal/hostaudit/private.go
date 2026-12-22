package hostaudit

// PrivateValue is a value of an item that only a caller with
// inventory:secrets may see, such as a serial number. Name is what a masked
// policy matches its patterns with.
type PrivateValue struct {
	Name  string
	Value *string
}

// Private is an item with such values. A list of them is masked for its
// caller; no filter looks into them, so none can tell what they are, and
// they must not be in the name of an item or the evidence of a finding.
type Private interface {
	PrivateValues() []PrivateValue
}
