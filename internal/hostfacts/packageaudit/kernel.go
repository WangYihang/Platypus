package packageaudit

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// restart judges whether the host should be restarted. That a system does not
// ask for it says nothing: not every one does.
func (k *kernels) restart() *Restart {
	r := &Restart{Running: k.Running}
	for _, v := range k.Installed {
		if flavour(v) == flavour(k.Running) && (r.Newest == "" || compareVersions(v, r.Newest) > 0) {
			r.Newest = v
		}
	}
	switch {
	case k.Required:
		r.State, r.Reason = Needed, "The system asks for it."
	case k.Reliable:
		r.State, r.Reason = NotNeeded, "The system does not ask for it."
	case k.Running == "":
		r.State, r.Reason = NotKnown, "The running kernel could not be read."
	case r.Newest != "" && compareVersions(r.Newest, k.Running) > 0:
		r.State, r.Reason, r.Guessed = Needed, "A newer kernel is installed than the one that runs.", true
	case slices.Contains(k.Installed, k.Running):
		r.State, r.Reason = NotNeeded, "The newest installed kernel runs. Services may still use old libraries."
	default:
		// As in a container, which has the kernel of its machine.
		r.State, r.Reason = NotKnown, "The running kernel is not among the installed ones."
	}
	return r
}

var (
	leadingVersion = regexp.MustCompile(`^[0-9][0-9.~+-]*`)
	// release is a part that has a number of the distribution, as in el9_4.
	release       = regexp.MustCompile(`^[a-z]*[0-9][0-9_]*$`)
	architectures = []string{"x86_64", "amd64", "arm64", "ppc64", "armv7l", "i686"}
	runs          = regexp.MustCompile(`[0-9]+|[A-Za-z]+`)
)

// flavour is what stays the same between versions of one kernel, such as
// generic or cloud-amd64.
func flavour(kernel string) string {
	rest := strings.FieldsFunc(leadingVersion.ReplaceAllString(kernel, ""), func(r rune) bool { return r == '.' || r == '-' })
	return strings.Join(slices.DeleteFunc(rest, func(part string) bool {
		return release.MatchString(part) && !slices.Contains(architectures, part)
	}), "-")
}

// compareVersions compares numbers as numbers and words as words; a number is
// newer than a word, as for rpm.
func compareVersions(a, b string) int {
	x, y := runs.FindAllString(a, -1), runs.FindAllString(b, -1)
	return slices.CompareFunc(x, y, func(p, q string) int {
		pn, qn := p[0] <= '9', q[0] <= '9'
		switch {
		case pn && qn:
			p, q = strings.TrimLeft(p, "0"), strings.TrimLeft(q, "0")
			return cmp.Or(cmp.Compare(len(p), len(q)), cmp.Compare(p, q))
		case pn != qn && pn:
			return 1
		case pn != qn:
			return -1
		}
		return cmp.Compare(p, q)
	})
}
