package api

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A webhook has no names or values of its own for what the API has of a
// host.
func TestWebhookHostDetailsAreThoseOfTheAPI(t *testing.T) {
	h := &storage.Host{
		OS: "linux", Platform: "debian", PlatformVersion: "13", Arch: "amd64", KernelVersion: "6.12", CPUModel: "EPYC", NumCPU: 4, MemTotalBytes: 8,
		PrimaryIP: "10.0.0.7", PublicIP: "203.0.113.1", PublicIPv4: "203.0.113.2", PublicIPv6: "2001:db8::1", PrimaryMAC: "02:00:00:00:00:07",
		BuildVersion: "2.0.0", FirstSeenAt: time.Unix(1, 0).UTC(), LastSeenAt: time.Unix(2, 0).UTC(),
	}
	response := toHostResponse(h)
	response.Tags = []operations.HostTagView{{Key: "env", Value: "prod"}}
	fields := func(v any) (out map[string]any) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	api, sent := fields(response), fields(alerts.NewHostDetails(h, []storage.HostTag{{Key: "env", Value: "prod", CreatedBy: "alice"}}))
	// HostFacts is one of the fields, and no part of the host in the API.
	if all := reflect.TypeFor[alerts.HostDetails]().NumField() - 1; len(sent) != all {
		t.Errorf("%d of %d fields are filled here: %v", len(sent), all, sent)
	}
	for name, value := range sent {
		if !reflect.DeepEqual(value, api[name]) {
			t.Errorf("%s is %v, in the API %v", name, value, api[name])
		}
	}
}
