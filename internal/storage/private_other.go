//go:build !unix

package storage

// SecureSQLiteFiles does nothing where files have no POSIX mode.
func SecureSQLiteFiles(string) {}

// WarnOpenDataDir does nothing where directories have no POSIX mode.
func WarnOpenDataDir(string) {}
