package docs

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
)

// The guide lists the codes the server has, with their status and
// whether to try again.
func TestAPIGuide_ListsEveryCode(t *testing.T) {
	raw, err := os.ReadFile("api.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]string{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| (\\d{3}) \\| .+ \\| (.+) \\|$").FindAllStringSubmatch(string(raw), -1) {
		documented[m[1]] = m[2] + " " + m[3]
	}
	for _, c := range apierror.Codes {
		if want := fmt.Sprintf("%d %s", c.Status, c.Retry); documented[string(c.Code)] != want {
			t.Errorf("api.md has %s as %q, want %q", c.Code, documented[string(c.Code)], want)
		}
		delete(documented, string(c.Code))
	}
	for code := range documented {
		t.Errorf("api.md lists %s, which the server does not have", code)
	}
}
