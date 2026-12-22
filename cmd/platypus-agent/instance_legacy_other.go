//go:build !linux

package main

// legacyAgentPID needs /proc (see instance_legacy_linux.go).
func legacyAgentPID(string) int { return 0 }
