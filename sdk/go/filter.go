package platypus

import (
	"fmt"
	"strings"
)

// Filter chooses hosts. A host must match all that is set.
type Filter struct {
	// Tags that the host has: role=web, or role for any value.
	Tags []string
	// Text that is part of its name, ID, address or system.
	Text string
	// Status is online, offline, pending or rejected, or several with commas.
	Status string
	// All says that every host is meant, where that must be said.
	All bool
}

func (f Filter) empty() bool { return len(f.Tags) == 0 && f.Text == "" && f.Status == "" }

// check refuses what the server would ignore, such as "role=" from a variable
// that is not set: it would reach more hosts than meant.
func (f Filter) check() error {
	for _, tag := range f.Tags {
		if key, value, hasValue := strings.Cut(tag, "="); strings.TrimSpace(key) == "" || hasValue && value == "" {
			return fmt.Errorf("%w: the tag %q has no value; write role=web, or role for any value", ErrFilter, tag)
		}
	}
	if f.Text != "" && strings.TrimSpace(f.Text) == "" {
		return fmt.Errorf("%w: the text is blank", ErrFilter)
	}
	return nil
}

// checkForMany is check for a call that changes something on every host.
func (f Filter) checkForMany() error {
	if f.empty() && !f.All {
		return fmt.Errorf("%w: it is empty; set All if every host is meant", ErrFilter)
	}
	if !f.empty() && f.All {
		return fmt.Errorf("%w: All goes with nothing else", ErrFilter)
	}
	return f.check()
}

// String is how the activity log shows it.
func (f Filter) String() string {
	var parts []string
	for _, tag := range f.Tags {
		parts = append(parts, "tag:"+tag)
	}
	if f.Text != "" {
		parts = append(parts, "text:"+f.Text)
	}
	if f.Status != "" {
		parts = append(parts, "status:"+f.Status)
	}
	if len(parts) == 0 {
		return "all"
	}
	return strings.Join(parts, ",")
}

// values splits at the commas.
func values(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}
