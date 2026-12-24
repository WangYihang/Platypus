package vulnerabilities

import (
	"cmp"
	"regexp"
	"strings"
)

// Each package manager orders versions in its own way. The three functions
// below return below 0 when a is older than b; the tests hold them against what
// dpkg, rpm and apk themselves said.

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// cutWhile returns the start of s that has only bytes that are ok, and the rest.
func cutWhile(s string, ok func(byte) bool) (head, rest string) {
	i := 0
	for i < len(s) && ok(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

// compareNumbers compares strings of digits of any length.
func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
}

// splitEpoch returns the number before the colon, 0 without one.
func splitEpoch(v string) (epoch, rest string) {
	if e, rest, ok := strings.Cut(v, ":"); ok {
		return e, rest
	}
	return "0", v
}

// splitRevision cuts at the last hyphen.
func splitRevision(v string) (version, revision string) {
	if i := strings.LastIndexByte(v, '-'); i >= 0 {
		return v[:i], v[i+1:]
	}
	return v, ""
}

func compareDeb(a, b string) int {
	ae, a := splitEpoch(a)
	be, b := splitEpoch(b)
	av, ar := splitRevision(a)
	bv, br := splitRevision(b)
	return cmp.Or(compareNumbers(ae, be), compareDebPart(av, bv), compareDebPart(ar, br))
}

// compareDebPart is verrevcmp of dpkg: text and numbers in turns.
func compareDebPart(a, b string) int {
	text := func(c byte) bool { return !isDigit(c) }
	for a != "" || b != "" {
		var x, y string
		x, a = cutWhile(a, text)
		y, b = cutWhile(b, text)
		for i := range max(len(x), len(y)) {
			if c := cmp.Compare(debOrder(x, i), debOrder(y, i)); c != 0 {
				return c
			}
		}
		x, a = cutWhile(a, isDigit)
		y, b = cutWhile(b, isDigit)
		if c := compareNumbers(x, y); c != 0 {
			return c
		}
	}
	return 0
}

// debOrder: a tilde is before the end, the end before letters, and those before
// everything else.
func debOrder(s string, i int) int {
	switch {
	case i >= len(s):
		return 0
	case s[i] == '~':
		return -1
	case isLetter(s[i]):
		return int(s[i])
	}
	return int(s[i]) + 256
}

func compareRPM(a, b string) int {
	ae, a := splitEpoch(a)
	be, b := splitEpoch(b)
	av, ar := splitRevision(a)
	bv, br := splitRevision(b)
	return cmp.Or(compareNumbers(ae, be), compareRPMPart(av, bv), compareRPMPart(ar, br))
}

// compareRPMPart is rpmvercmp.
func compareRPMPart(a, b string) int {
	separator := func(c byte) bool { return !isDigit(c) && !isLetter(c) && c != '~' && c != '^' }
	for {
		_, a = cutWhile(a, separator)
		_, b = cutWhile(b, separator)
		if c, special := compareRPMSpecial(a, b); special {
			if c != 0 {
				return c
			}
			a, b = a[1:], b[1:]
			continue
		}
		if a == "" || b == "" {
			return cmp.Compare(len(a), len(b))
		}
		kind := isLetter
		if isDigit(a[0]) {
			kind = isDigit
		}
		var x, y string
		x, a = cutWhile(a, kind)
		y, b = cutWhile(b, kind)
		if c := compareRPMRun(x, y); c != 0 {
			return c
		}
	}
}

// compareRPMRun compares x, only digits or only letters, with y, which is empty
// when it has none of that kind there: digits are newer than letters.
func compareRPMRun(x, y string) int {
	switch number := isDigit(x[0]); {
	case y == "" && number:
		return 1
	case y == "":
		return -1
	case number:
		return compareNumbers(x, y)
	}
	return cmp.Compare(x, y)
}

// compareRPMSpecial looks at a tilde, older than the end, and a caret, newer than
// the end but older than anything else. It is 0 for the same sign on both sides.
func compareRPMSpecial(a, b string) (c int, special bool) {
	sign := func(s string, c byte) bool { return s != "" && s[0] == c }
	switch tilde, caret := [2]bool{sign(a, '~'), sign(b, '~')}, [2]bool{sign(a, '^'), sign(b, '^')}; {
	case tilde == [2]bool{true, true}, caret == [2]bool{true, true}:
		return 0, true
	case tilde[0]:
		return -1, true
	case tilde[1]:
		return 1, true
	case !caret[0] && !caret[1]:
		return 0, false
	case a == "", b != "" && caret[0]:
		return -1, true
	}
	return 1, true
}

var (
	apkVersion  = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)*)([a-z]?)((?:_[a-z]+[0-9]*)*)(?:~[0-9a-f]+)?(?:-r([0-9]+))?$`)
	apkSuffix   = regexp.MustCompile(`_([a-z]+)([0-9]*)`)
	apkSuffixes = map[string]int{"alpha": -4, "beta": -3, "pre": -2, "rc": -1, "cvs": 1, "svn": 2, "git": 3, "hg": 4, "p": 5}
)

// compareAPK is for versions that apkVersion matches; Match leaves out the others.
func compareAPK(a, b string) int {
	x, y := apkVersion.FindStringSubmatch(a), apkVersion.FindStringSubmatch(b)
	if x == nil || y == nil {
		return cmp.Compare(a, b)
	}
	return cmp.Or(compareAPKNumbers(strings.Split(x[1], "."), strings.Split(y[1], ".")), cmp.Compare(x[2], y[2]),
		compareAPKSuffixes(apkSuffix.FindAllStringSubmatch(x[3], -1), apkSuffix.FindAllStringSubmatch(y[3], -1)),
		cmp.Compare(min(len(x[4]), 1), min(len(y[4]), 1)), compareNumbers(x[4], y[4]))
}

// compareAPKNumbers: from the second on, a number that starts with 0 is read as
// the digits after a decimal point.
func compareAPKNumbers(a, b []string) int {
	for i := range min(len(a), len(b)) {
		c := compareNumbers(a[i], b[i])
		if i > 0 && (a[i][0] == '0' || b[i][0] == '0') {
			c = cmp.Compare(a[i], b[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a), len(b))
}

func compareAPKSuffixes(a, b [][]string) int {
	at := func(s [][]string, i int) (order int, number string) {
		if i >= len(s) {
			return 0, ""
		}
		return apkSuffixes[s[i][1]], s[i][2]
	}
	for i := range max(len(a), len(b)) {
		x, n := at(a, i)
		y, m := at(b, i)
		if c := cmp.Or(cmp.Compare(x, y), compareNumbers(n, m)); c != 0 {
			return c
		}
	}
	return 0
}
