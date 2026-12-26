package version

import "testing"

func TestDevVersion(t *testing.T) {
	cases := []struct {
		rev   string
		dirty bool
		want  string
	}{
		{"", false, "v0.0.0-dev"},
		{"0123456789abcdef0123", false, "v0.0.0-dev+0123456789ab"},
		{"abc", true, "v0.0.0-dev+abc.dirty"},
	}
	for _, c := range cases {
		if got := devVersion(c.rev, c.dirty); got != c.want {
			t.Errorf("devVersion(%q, %v) = %q, want %q", c.rev, c.dirty, got, c.want)
		}
	}
}

func TestFillKeepsInjectedValues(t *testing.T) {
	saved := [3]string{Version, Commit, Date}
	t.Cleanup(func() { Version, Commit, Date = saved[0], saved[1], saved[2] })

	Version, Commit, Date = "v2.0.0-rc.1", "deadbeef", "2026-01-02T03:04:05Z"
	fill("cafef00d", "2020-01-01T00:00:00Z", true)
	if Version != "v2.0.0-rc.1" || Commit != "deadbeef" || Date != "2026-01-02T03:04:05Z" {
		t.Fatalf("injected values overwritten: %q %q %q", Version, Commit, Date)
	}

	Version, Commit, Date = DevVersion, "", ""
	fill("cafef00d", "2020-01-01T00:00:00Z", false)
	if Version != "v0.0.0-dev+cafef00d" || Commit != "cafef00d" || Date != "2020-01-01T00:00:00Z" {
		t.Fatalf("dev fill = %q %q %q", Version, Commit, Date)
	}

	Version, Commit, Date = DevVersion, "", ""
	fill("", "", false)
	if Version != DevVersion || Commit != "unknown" || Date == "" {
		t.Fatalf("no-vcs fill = %q %q %q", Version, Commit, Date)
	}
}

func TestIsDevAndPrerelease(t *testing.T) {
	if !IsDev("v0.0.0-dev+abc") || !IsDev("") || IsDev("v2.0.0-rc.1") {
		t.Error("IsDev misclassifies")
	}
	if !IsPrerelease("v2.0.0-rc.1") || IsPrerelease("v2.0.0") || IsPrerelease("v2.0.0+meta-data") {
		t.Error("IsPrerelease misclassifies")
	}
}

func TestOlderRelease(t *testing.T) {
	for _, tc := range []struct {
		v, current string
		want       bool
	}{
		{"v2.0.0-rc.1", "v2.0.0-rc.2", true},
		{"v2.0.0-rc.9", "v2.0.0-rc.10", true},
		{"v2.0.0-rc.2", "v2.0.0", true},
		{"1.9.0", "v2.0.0", true},
		{"v2.0.0", "v2.0.0", false},
		{"v2.0.0+build", "v2.0.0", false},
		{"v2.0.1", "v2.0.0", false},
		{"0.0.0-dev", "v2.0.0", false},
		{"v2.0.0", "v0.0.0-dev+abc", false},
		{"", "v2.0.0", false},
		{"nightly", "v2.0.0", false},
		{"v2.0.0", "", false},
	} {
		if got := OlderRelease(tc.v, tc.current); got != tc.want {
			t.Errorf("OlderRelease(%q, %q) = %v; want %v", tc.v, tc.current, got, tc.want)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.10.0", "1.9.0", 1},
		{"1.9.0", "1.10.0", -1},
		{"v1.2.3", "1.2.3", 0},
		{"v2.0.0-rc.1", "v2.0.0-rc.2", -1},
		{"v2.0.0-rc.10", "v2.0.0-rc.9", 1},
		{"2.0.0", "2.0.0-rc.1", 1},
		{"1.6.0+abc", "1.6.0", 0},
		{"1.0.0", "garbage", 1},
		{"garbage", "1.0.0", -1},
		{"a", "b", -1},
	} {
		if got := Compare(tc.a, tc.b); got != tc.want {
			t.Errorf("Compare(%q, %q) = %d; want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestFull(t *testing.T) {
	defer func(v, e string) { Version, Edition = v, e }(Version, Edition)
	Version = "v2.8.0"
	for edition, want := range map[string]string{"": "v2.8.0", "example.12": "v2.8.0 (Example 12)", "x": "v2.8.0 (X)"} {
		if Edition = edition; Full() != want {
			t.Errorf("%q: %q, want %q", edition, Full(), want)
		}
	}
}
