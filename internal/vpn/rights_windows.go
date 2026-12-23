package vpn

import (
	"errors"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
)

func init() { tun.WintunTunnelType = "Platypus" }

func checkRights() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("--vpn needs administrator rights to make the network card; start the command in a terminal that runs as administrator")
	}
	return nil
}

// DropRights does nothing: a process of Windows cannot simply give them up.
func DropRights() error { return nil }
