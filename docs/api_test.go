package docs

import (
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
)

// The guide lists the codes the server has, with their status and
// whether to try again. The Chinese one is written by hand, so there
// only the code and the status can be compared.
func TestAPIGuide_ListsEveryCode(t *testing.T) {
	row := regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| (\\d{3}) \\| .+ \\| (.+) \\|$")
	for path, translated := range map[string]bool{"api.md": false, "zh/api.md": true} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		type entry struct{ status, retry string }
		documented := map[string]entry{}
		for _, m := range row.FindAllStringSubmatch(string(raw), -1) {
			documented[m[1]] = entry{m[2], m[3]}
		}
		for _, c := range apierror.Codes {
			got, want := documented[string(c.Code)], entry{strconv.Itoa(c.Status), c.Retry}
			if translated {
				want.retry = got.retry
			}
			if got != want {
				t.Errorf("%s has %s as %+v, want %+v", path, c.Code, got, want)
			}
			delete(documented, string(c.Code))
		}
		for code := range documented {
			t.Errorf("%s lists %s, which the server does not have", path, code)
		}
	}
}
