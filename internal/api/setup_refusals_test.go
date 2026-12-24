package api

import (
	"testing"
	"time"
)

func TestSetupRefusalsCountByAddressAndWindow(t *testing.T) {
	r, now := newSetupRefusals(), time.Now()
	r.now, r.maxKeys = func() time.Time { return now }, 2
	refused := func(ip string, audited, wantFirst bool, wantWait time.Duration) {
		t.Helper()
		if first, wait := r.Refused(ip, audited); first != wantFirst || wait != wantWait {
			t.Errorf("%s: first %v, wait %s; want %v, %s", ip, first, wait, wantFirst, wantWait)
		}
	}
	refused("2001:db8::1", false, false, 0)
	refused("2001:db8::2", true, true, 0) // the same network
	for range setupMaxRefusals - 2 {
		refused("2001:db8::1", true, false, 0)
	}
	now = now.Add(time.Minute)
	refused("2001:db8::1", true, false, setupRefusalWindow-time.Minute)
	refused("192.0.2.1", true, true, 0)
	now = now.Add(setupRefusalWindow - time.Minute)
	refused("2001:db8::1", true, true, 0)
	refused("192.0.2.2", true, true, 0)
	if len(r.addrs) != 2 {
		t.Errorf("%d addresses", len(r.addrs))
	}
}
