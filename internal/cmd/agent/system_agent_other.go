//go:build !linux && !windows && !darwin

package agent

// agentsOfSystem are not known here.
func agentsOfSystem() []systemAgent { return nil }
