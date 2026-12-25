//go:build !linux && !windows

package agent

// agentOfSystem: only Linux and Windows tell without rights.
func agentOfSystem() (who, how string) { return "", "" }
