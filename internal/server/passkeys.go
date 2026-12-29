package server

import (
	"context"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/passkey"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// passkeyPlaces are the addresses where people can sign in with a passkey: those
// of the settings, --external-addr and --web-url. What a request says of its own
// address decides nothing.
func passkeyPlaces(cfg *config.Options, reg *settings.Registry) *operations.Passkeys {
	return &operations.Passkeys{
		Addresses: passkey.Addresses{Local: cfg.Dev},
		Known: func(ctx context.Context) ([]string, error) {
			known, err := reg.KnownAddresses(ctx)
			if web := passkey.FromURL(cfg.WebURL); err == nil && web != "" {
				known = append(known, web)
			}
			return known, err
		},
		OwnCertificate: func() bool { return certProject(cfg) != "" },
	}
}
