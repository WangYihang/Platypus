//go:build !linux

package ingress

import "net"

func limitUnsent(*net.TCPConn) {}
