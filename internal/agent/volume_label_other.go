//go:build !windows

package agent

// volumeLabel is the name of a volume, which only Windows reports.
func volumeLabel(string) string { return "" }
