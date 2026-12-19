//go:build android || linux

package androiddns

import (
	"net"
	"os"
	"runtime"
	"time"
)

// Test seams; production values are the Android defaults.
var (
	socketPath             = "/dev/socket/dnsproxyd"
	resolvConfPath         = "/etc/resolv.conf"
	androidMarkerPath      = "/dev/__properties__"
	runtimeGOOS            = runtime.GOOS
	socketAvailableTimeout = 5 * time.Second
)

// Install wires the pure-Go resolver to Android's netd when the process
// has no usable /etc/resolv.conf. It reports whether the resolver was
// changed.
//
// A CGO_ENABLED=0 Go binary cannot use bionic's getaddrinfo, and Android
// has no /etc/resolv.conf. Go's resolver consequently falls back to
// 127.0.0.1:53 / [::1]:53 and every lookup fails with connection refused.
// netd's dnsproxyd socket is the same resolver every Android app uses; it
// follows the active network, VPN and Private DNS settings.
//
// It is a no-op on ordinary Linux: there /etc/resolv.conf exists, or the
// bionic property-service marker (/dev/__properties__) is absent.
func Install() bool {
	if !onAndroid() || hasResolvConf() || !dnsproxydAvailable() {
		return false
	}
	net.DefaultResolver.PreferGo = true
	net.DefaultResolver.Dial = resolverDial
	return true
}

func onAndroid() bool {
	if runtimeGOOS == "android" {
		return true
	}
	// Static linux binaries also run under Android kernels (Termux).
	// /dev/__properties__ is bionic's property-service backing store:
	// present on every Android >= 5, never on regular Linux.
	_, err := os.Stat(androidMarkerPath)
	return err == nil
}

func hasResolvConf() bool {
	fi, err := os.Stat(resolvConfPath)
	return err == nil && fi.Size() > 0
}

func dnsproxydAvailable() bool {
	c, err := net.DialTimeout("unix", socketPath, socketAvailableTimeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
