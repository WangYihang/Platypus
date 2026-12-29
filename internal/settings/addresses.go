package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// maxAddresses bounds the list; the last ones are forgotten first.
const maxAddresses = 20

const addressesFor = 10 * time.Second

// Addresses are the addresses (HOST:PORT) that agents may use for this server.
// New install commands use the first. The list has what an administrator set
// and --external-addr, unless that is a quick tunnel and another took its
// place. See docs/design/server-addresses.md.
func (r *Registry) Addresses(ctx context.Context) []string {
	list, err := r.KnownAddresses(ctx)
	if err != nil {
		// Without the list, agents that use another address would be refused.
		log.L.Warn("server_addresses_not_read", "error", err.Error())
		if last := r.addresses.Load(); last != nil {
			return slices.Clone(*last)
		}
	}
	if err == nil {
		kept := slices.Clone(list)
		r.addresses.Store(&kept)
	}
	return list
}

// KnownAddresses is Addresses for whom an incomplete list will not do. With an
// error it has --external-addr alone.
func (r *Registry) KnownAddresses(ctx context.Context) ([]string, error) {
	list, err := r.savedAddresses(ctx)
	if r.cfg != nil && r.cfg.ExternalAddr != "" && !hasAddress(list, r.cfg.ExternalAddr) && (len(list) == 0 || r.notStored.Load() || !quickTunnel(r.cfg.ExternalAddr)) {
		list = append(list, r.cfg.ExternalAddr)
	}
	return list, err
}

// AddressesForAgents are the Addresses that lead here from another host, read
// at most every addressesFor: each link asks.
func (r *Registry) AddressesForAgents(ctx context.Context) []string {
	r.told.Lock()
	defer r.told.Unlock()
	if time.Since(r.told.at) > addressesFor {
		r.told.list = slices.DeleteFunc(r.Addresses(ctx), func(a string) bool {
			host := link.NormalizeHost(a)
			ip, err := netip.ParseAddr(host)
			return host == "localhost" || err == nil && (ip.IsLoopback() || ip.IsUnspecified())
		})
		r.told.at = time.Now()
	}
	return r.told.list
}

// Address is the first of Addresses, "" when there is none.
func (r *Registry) Address(ctx context.Context) string {
	if list := r.Addresses(ctx); len(list) > 0 {
		return list[0]
	}
	return ""
}

// HasAddress reports whether addr is one of Addresses, with its port.
func (r *Registry) HasAddress(ctx context.Context, addr string) bool {
	return hasAddress(r.Addresses(ctx), addr)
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
// UI. The one before stays known, but for a quick tunnel.
func (r *Registry) ExternalAddrGiven(ctx context.Context) error {
	err := r.storeExternalAddr(ctx)
	r.notStored.Store(err != nil)
	return err
}

func (r *Registry) storeExternalAddr(ctx context.Context) error {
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
		replaced := list[0]
		list = slices.DeleteFunc(list, func(a string) bool { return link.SameEndpoint(a, now) || quickTunnel(a) && (a == replaced || a == was) })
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

// quickTunnel reports whether addr is a random name of Cloudflare. Once it is
// replaced it never comes back to this server, but may go to somebody else's.
func quickTunnel(addr string) bool {
	return strings.HasSuffix(link.NormalizeHost(addr), ".trycloudflare.com")
}

func hasAddress(list []string, addr string) bool {
	return slices.ContainsFunc(list, func(a string) bool { return link.SameEndpoint(a, addr) })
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
