package vpn

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"
)

// cardName is the name to ask for; the system may answer with another.
func cardName(goos string) string {
	switch goos {
	case "darwin":
		return "utun"
	case "windows":
		return fmt.Sprintf("Platypus-%d", os.Getpid())
	}
	return "platypus%d"
}

// setup returns the commands that give card its addresses and routes. The
// system forgets both with the card, so nothing undoes them.
func setup(goos, card string, own, networks []netip.Prefix) ([][]string, error) {
	var out [][]string
	switch goos {
	case "linux":
		for _, a := range own {
			out = append(out, []string{"ip", "address", "add", a.String(), "dev", card})
		}
		out = append(out, []string{"ip", "link", "set", "dev", card, "up"})
		for _, n := range networks {
			out = append(out, []string{"ip", "route", "add", n.String(), "dev", card})
		}
	case "darwin":
		for _, a := range own {
			out = append(out, byFamily(a,
				[]string{"/sbin/ifconfig", card, "inet", a.String(), a.Addr().String(), "alias"},
				[]string{"/sbin/ifconfig", card, "inet6", a.String(), "alias"}))
		}
		out = append(out, []string{"/sbin/ifconfig", card, "up"})
		for _, n := range networks {
			out = append(out, []string{"/sbin/route", "-q", "-n", "add", byFamily(n, "-inet", "-inet6"), n.String(), "-interface", card})
		}
	case "windows":
		for _, a := range own {
			out = append(out, byFamily(a,
				[]string{"netsh", "interface", "ipv4", "set", "address", "name=" + card, "source=static", "address=" + a.Addr().String(), "mask=255.255.255.255", "store=active"},
				[]string{"netsh", "interface", "ipv6", "add", "address", "interface=" + card, "address=" + a.String(), "store=active"}))
		}
		for _, n := range networks {
			out = append(out, []string{"netsh", "interface", byFamily(n, "ipv4", "ipv6"), "add", "route", "prefix=" + n.String(), "interface=" + card, "store=active"})
		}
	default:
		return nil, errors.New("there is no --vpn for this system")
	}
	return out, nil
}

func byFamily[T any](p netip.Prefix, v4, v6 T) T {
	if p.Addr().Is4() {
		return v4
	}
	return v6
}

// run runs the commands up to the first that fails.
func run(commands [][]string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, c := range commands {
		out, err := exec.CommandContext(ctx, c[0], c[1:]...).CombinedOutput() //nolint:gosec // G204: the commands of setup, without a shell
		if err != nil {
			return fmt.Errorf("%s: %w: %s", strings.Join(c, " "), err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}
