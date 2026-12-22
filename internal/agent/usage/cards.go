package usage

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// loopbacks names the loopback interfaces.
func loopbacks() map[string]bool {
	out := map[string]bool{}
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagLoopback != 0 {
			out[i.Name] = true
		}
	}
	return out
}

// isCard tells a network card from a bridge, tunnel or virtual
// interface, whose traffic also passes a card and would count twice.
func isCard(name string) bool {
	switch runtime.GOOS {
	case "linux":
		_, err := os.Stat(filepath.Join("/sys/class/net", filepath.Base(name), "device"))
		return err == nil
	case "darwin":
		return strings.HasPrefix(name, "en")
	case "windows":
		return !strings.HasPrefix(name, "vEthernet")
	}
	return true
}
