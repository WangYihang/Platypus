package website

import (
	"os"
	"strings"
	"testing"
)

// The address is in one more place, the build of the website. Once servers
// have one, both must be the same.
func TestAddressIsTheWebsite(t *testing.T) {
	raw, err := os.ReadFile("../../website/site.config.mjs")
	if err != nil {
		t.Fatal(err)
	}
	if Address == "" {
		return
	}
	if !strings.HasPrefix(Address, "https://") || strings.HasSuffix(Address, "/") || !strings.Contains(string(raw), `"`+Address+`"`) {
		t.Errorf("Address is %q, which is not the SITE of website/site.config.mjs", Address)
	}
}
