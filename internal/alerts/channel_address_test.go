package alerts

import (
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A setting is part of the address, but for those that only say what messages
// have. A new one of those is added here by hand, after a look at who may
// switch it on.
func TestAddressOfEveryKind(t *testing.T) {
	says := []string{"host_details", "weekly_report", "addresses", "people", "note"}
	for _, kind := range ChannelKinds() {
		address := 0
		for name := range channelKinds[kind].settings {
			stored := storage.ChannelSettings{name: "old"}
			is := AddressChanged(stored, storage.ChannelSettings{name: "new"})
			if is == slices.Contains(says, name) {
				t.Errorf("%s: %s is part of the address: %v", kind, name, is)
			}
			if AddressChanged(stored, storage.ChannelSettings{name: "old"}) || is != AddressChanged(stored, storage.ChannelSettings{name: ""}) {
				t.Errorf("%s: %s that stays, or goes", kind, name)
			}
			if is {
				address++
			}
		}
		if address == 0 {
			t.Errorf("%s has no address", kind)
		}
	}
}
