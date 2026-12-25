//go:build !linux && !windows && !darwin

package agent

// agentOfSystem is not known here.
func agentOfSystem() (who, how string) { return "", "" }
