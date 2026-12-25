package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// maxAddresses bounds the list; the last ones are forgotten first.
const maxAddresses = 20

// Addresses are the addresses (HOST:PORT) that agents may use for this server.
// New install commands use the first. The list has what an administrator set
// and always --external-addr. See docs/design/server-addresses.md.
func (r *Registry) Addresses(ctx context.Context) []string {
	list, err := r.savedAddresses(ctx)
	if err != nil {
		// Without the list, agents that use another address would be refused.
		log.L.Warn("server_addresses_not_read", "error", err.Error())
		if last := r.addresses.Load(); last != nil {
			return slices.Clone(*last)
		}
	}
	if r.cfg != nil && r.cfg.ExternalAddr != "" && !hasAddress(list, r.cfg.ExternalAddr) {
		list = append(list, r.cfg.ExternalAddr)
	}
	if err == nil {
		kept := slices.Clone(list)
		r.addresses.Store(&kept)
	}
	return list
}

// Address is the first of Addresses, "" when there is none.
func (r *Registry) Address(ctx context.Context) string {
	if list := r.Addresses(ctx); len(list) > 0 {
		return list[0]
	}
	return ""
}

// RememberedAddresses is the JSON value of KeyServerAddresses that also has
// addr, for agents only: new install commands keep their address.
func (r *Registry) RememberedAddresses(ctx context.Context, addr string) string {
	list := r.Addresses(ctx)
	if !hasAddress(list, addr) {
		list = slices.Insert(list, min(1, len(list)), addr)
	}
	return addressesJSON(list)
}

// ExternalAddrGiven makes --external-addr the first address if it changed since
// the last start: who changes it wants it used, also after a change in the web
// UI. The one before stays known.
func (r *Registry) ExternalAddrGiven(ctx context.Context) error {
	now, was := r.cfg.ExternalAddr, ""
	if _, err := r.db.State(ctx, storage.StateExternalAddr, &was); err != nil || was == now {
		return err
	}
	list, err := r.savedAddresses(ctx)
	if err != nil {
		return err
	}
	if was != "" && !hasAddress(list, was) {
		list = slices.Insert(list, min(1, len(list)), was)
	}
	if len(list) > 0 {
		list = slices.DeleteFunc(list, func(a string) bool { return sameAddress(a, now) })
		if err := r.Set(ctx, KeyServerAddresses, addressesJSON(slices.Insert(list, 0, now)), storage.SystemUserID); err != nil {
			return err
		}
	}
	return r.db.SetState(ctx, storage.StateExternalAddr, now)
}

func (r *Registry) savedAddresses(ctx context.Context) ([]string, error) {
	if r.db == nil {
		return nil, nil
	}
	row, err := r.db.AdminSettings().Get(ctx, KeyServerAddresses)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []string
	if err := json.Unmarshal([]byte(row.Value), &list); err != nil {
		return nil, fmt.Errorf("setting %s: %w", KeyServerAddresses, err)
	}
	return list, nil
}

func addressesJSON(list []string) string {
	raw, _ := json.Marshal(list[:min(len(list), maxAddresses)])
	return string(raw)
}

func sameAddress(a, b string) bool {
	_, portA, _ := net.SplitHostPort(a)
	_, portB, _ := net.SplitHostPort(b)
	return portA == portB && link.NormalizeHost(a) == link.NormalizeHost(b)
}

func hasAddress(list []string, addr string) bool {
	return slices.ContainsFunc(list, func(a string) bool { return sameAddress(a, addr) })
}

func validateAddresses(list []string) error {
	if len(list) > maxAddresses {
		return fmt.Errorf("%w: at most %d addresses", ErrBadValue, maxAddresses)
	}
	for _, a := range list {
		if err := link.CheckEndpoint(a); err != nil {
			return fmt.Errorf("%w: %w", ErrBadValue, err)
		}
	}
	return nil
}
