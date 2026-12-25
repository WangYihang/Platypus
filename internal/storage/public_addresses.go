package storage

import (
	"encoding/json"
	"fmt"
)

// PublicAddress is an address of a host on the internet, and how it was found.
type PublicAddress struct {
	IP string `json:"ip"`
	// Source is "link", "stun" or "website".
	Source string `json:"source"`
	// By is the STUN server or website that said it, "" for this server.
	By string `json:"by,omitempty"`
}

// publicAddressesJSON is the column of l, NULL for none.
func publicAddressesJSON(l []PublicAddress) any {
	if len(l) == 0 {
		return nil
	}
	b, _ := json.Marshal(l) // plain strings
	return string(b)
}

func parsePublicAddresses(s string) (l []PublicAddress, err error) {
	if s == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		return nil, fmt.Errorf("hosts: decode public_addresses: %w", err)
	}
	return l, nil
}
