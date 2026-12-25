package storage

import (
	"cmp"
	"database/sql"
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

// publicAddressList reads that column.
type publicAddressList []PublicAddress

func (l *publicAddressList) Scan(v any) error {
	*l = nil
	var text sql.NullString
	if err := text.Scan(v); err != nil || text.String == "" {
		return err
	}
	if err := json.Unmarshal([]byte(text.String), l); err != nil {
		return fmt.Errorf("hosts: decode public_addresses: %w", err)
	}
	return nil
}

// mergePublicAddresses takes the addresses of ident, if it has any.
func (h *Host) mergePublicAddresses(ident *HostIdentity) {
	if ident.PublicIPv4 != "" || ident.PublicIPv6 != "" {
		h.PublicAddresses = ident.PublicAddresses
	}
	h.PublicIPv4 = cmp.Or(ident.PublicIPv4, h.PublicIPv4)
	h.PublicIPv6 = cmp.Or(ident.PublicIPv6, h.PublicIPv6)
}
