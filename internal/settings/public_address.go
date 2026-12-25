package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/WangYihang/Platypus/internal/storage"
)

// maxSTUNServers: a host asks all of them at once.
const maxSTUNServers = 5

// PublicAddress is what agents may ask for the address of their host (#679).
type PublicAddress struct {
	Websites    bool
	STUNServers []string // host:port
}

// PublicAddress reads the database: after an error no website must be asked
// that an admin switched off.
func (r *Registry) PublicAddress(ctx context.Context) (PublicAddress, error) {
	p := PublicAddress{Websites: DefaultPublicAddressWebsites}
	if r.db == nil {
		return p, nil
	}
	for key, to := range map[string]any{KeyPublicAddressWebsites: &p.Websites, KeyPublicAddressSTUNServers: &p.STUNServers} {
		row, err := r.db.AdminSettings().Get(ctx, key)
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err == nil {
			err = json.Unmarshal([]byte(row.Value), to)
		}
		if err != nil {
			return PublicAddress{}, err
		}
	}
	return p, nil
}

func validateSTUNServers(l []string) error {
	if len(l) > maxSTUNServers {
		return fmt.Errorf("%w: at most %d STUN servers", ErrBadValue, maxSTUNServers)
	}
	for _, s := range l {
		host, port, err := net.SplitHostPort(s)
		if n, bad := strconv.ParseUint(port, 10, 16); err != nil || bad != nil || n == 0 || host == "" || len(s) > 255 {
			return fmt.Errorf("%w: %q is not host:port, such as stun.example.com:3478", ErrBadValue, s)
		}
	}
	return nil
}
