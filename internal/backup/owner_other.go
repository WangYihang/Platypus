//go:build !unix

package backup

func giveTo(_, _ string) error { return nil }
