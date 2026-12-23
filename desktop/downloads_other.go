//go:build !linux

package main

// askWhereToSave does nothing: WebView2 on Windows picks a free name in the
// download folder, and Wails has no downloads on macOS.
func askWhereToSave() {}
