package vulnerabilities

import (
	"cmp"
	"os"
	"strings"
	"testing"
)

// TestVersionOrder: testdata/versions.txt has pairs of versions, most from the
// OSV data, with what dpkg 1.21, rpm 4.20 and apk 2.14 said of them.
func TestVersionOrder(t *testing.T) {
	data, err := os.ReadFile(cmp.Or(os.Getenv("VERSIONS"), "testdata/versions.txt"))
	if err != nil {
		t.Fatal(err)
	}
	compare := map[string]func(a, b string) int{"deb": compareDeb, "rpm": compareRPM, "apk": compareAPK}
	want := map[string]int{"-1": -1, "0": 0, "1": 1}
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if got := compare[f[0]](f[1], f[2]); got != want[f[3]] {
			t.Errorf("%s: %s and %s: %d, want %s", f[0], f[1], f[2], got, f[3])
		}
		if there, back := compare[f[0]](f[1], f[2]), compare[f[0]](f[2], f[1]); there != -back {
			t.Errorf("%s: %s and %s: %d, the other way round %d", f[0], f[1], f[2], there, back)
		}
	}
}
