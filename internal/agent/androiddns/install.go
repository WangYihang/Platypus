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

// Install has Go ask Android's netd when there is no usable /etc/resolv.conf,
// and reports whether it did. Without cgo Go cannot use bionic's getaddrinfo;
// it would ask 127.0.0.1:53 and fail. netd's dnsproxyd socket is what every
// app uses, with the VPN and Private DNS.
//
// It does nothing on other Linux systems, which have /etc/resolv.conf or lack
// /dev/__properties__.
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
