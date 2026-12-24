package secondfactor

import (
	"net/url"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// The values of RFC 6238, appendix B, for SHA-1, cut to six digits.
func TestCodeMatchesTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := Code(secret, Step(time.Unix(unix, 0))); got != want {
			t.Errorf("at %d: %s, want %s", unix, got, want)
		}
	}
}

func TestMatchAllowsOneStep(t *testing.T) {
	secret, now := []byte("12345678901234567890"), time.Unix(1111111111, 0)
	for off, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		step, ok := Match(secret, Code(secret, Step(now)+off), now)
		if ok != want || ok && step != Step(now)+off {
			t.Errorf("%d steps off: %d, %v", off, step, ok)
		}
	}
	d, ok := ClockDifference(secret, Code(secret, Step(now)+8), now)
	if !ok || d != 4*time.Minute {
		t.Errorf("four minutes ahead: %s, %v", d, ok)
	}
	if d, ok := ClockDifference(secret, Code(secret, Step(now)-21), now); ok || d != 0 {
		t.Error("more than ten minutes is found")
	}
}

func TestSecretText(t *testing.T) {
	secret := NewSecret()
	if len(secret) != 32 || secret == NewSecret() {
		t.Fatalf("secret %q", secret)
	}
	if _, err := ParseSecret(secret[:4] + " " + secret[4:]); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"", "ABCD", secret[:31] + "1"} {
		if _, err := ParseSecret(bad); err == nil {
			t.Errorf("%q is taken", bad)
		}
	}
}

func TestURI(t *testing.T) {
	got := URI("SECRET", "Platypus (a.example)", "li & co")
	u, err := url.Parse(got)
	if err != nil || u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/Platypus (a.example):li & co" {
		t.Fatalf("%s: %v", got, err)
	}
	if q := u.Query(); q.Get("secret") != "SECRET" || q.Get("issuer") != "Platypus (a.example)" {
		t.Error(got)
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, hashes := NewRecoveryCodes()
	seen := map[string]bool{}
	for i, c := range codes {
		if len(c) != 19 || seen[c] {
			t.Errorf("code %q", c)
		}
		seen[c] = true
		if HashRecoveryCode(" "+c[:4]+" "+c[5:]) != hashes[i] {
			t.Errorf("%q typed with spaces is another code", c)
		}
		if _, app := IsAppCode(c); app {
			t.Errorf("%q counts as a code of the app", c)
		}
	}
	if len(codes) != RecoveryCodes || len(hashes) != RecoveryCodes {
		t.Error(len(codes), len(hashes))
	}
	if code, app := IsAppCode("123 456"); !app || code != "123456" {
		t.Error("the digits with a space are no code of the app")
	}
}

func TestLockFor(t *testing.T) {
	for n, want := range map[int]time.Duration{
		0: 0, 4: 0, 5: 30 * time.Second, 6: time.Minute, 10: 16 * time.Minute, 16: 1024 * time.Minute, 17: 24 * time.Hour, 1 << 40: 24 * time.Hour,
	} {
		if got := LockFor(n); got != want {
			t.Errorf("after %d: %s, want %s", n, got, want)
		}
	}
}

func TestRequiredOf(t *testing.T) {
	for _, c := range []struct {
		require string
		role    user.Role
		perms   []string
		want    bool
	}{
		{RequireNobody, user.RoleAdmin, nil, false},
		{"", user.RoleAdmin, nil, false},
		{RequireEverybody, user.RoleViewer, nil, true},
		{RequireAdministrators, user.RoleAdmin, nil, true},
		{RequireAdministrators, "helpdesk", []string{"hosts:read", "admin:users"}, true},
		{RequireAdministrators, user.RoleOperator, []string{"projects:create"}, false},
	} {
		if got := RequiredOf(c.require, c.role, c.perms); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
