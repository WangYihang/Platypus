package confirmation

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestReceipt(t *testing.T) {
	for name, kek := range map[string]string{"with a KEK": strings.Repeat("ab", 32), "without one": ""} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PLATYPUS_CA_KEK", kek)
			now := time.Now()
			receipt, ends, err := New(Of{"session", "a"}, "passkey", now)
			if err != nil {
				t.Fatal(err)
			}
			if left := ends.Sub(now); left > Lasts || left < Lasts-time.Second {
				t.Errorf("it lasts %v", left)
			}
			for _, at := range []time.Time{now, now.Add(Lasts - time.Second)} {
				if method, err := Check(receipt, Of{"session", "a"}, at); err != nil || method != "passkey" {
					t.Errorf("after %v: %q, %v", at.Sub(now), method, err)
				}
			}
			raw, _ := base64.RawURLEncoding.DecodeString(receipt)
			with := func(change func(b []byte) []byte) string {
				return base64.RawURLEncoding.EncodeToString(change(append([]byte(nil), raw...)))
			}
			for what, c := range map[string]struct {
				receipt string
				of      Of
				at      time.Time
			}{
				"another session":  {receipt, Of{"session2", "a"}, now},
				"no session":       {receipt, Of{"", "a"}, now},
				"another password": {receipt, Of{"session", "b"}, now},
				"moved over":       {receipt, Of{"sessiona", ""}, now},
				"too old":          {receipt, Of{"session", "a"}, now.Add(Lasts)},
				"none":             {"", Of{"session", "a"}, now},
				"not one":          {"receipt", Of{"session", "a"}, now},
				"too long":         {strings.Repeat("A", 1<<16), Of{"session", "a"}, now},
				"a later end":      {with(func(b []byte) []byte { b[5]++; return b }), Of{"session", "a"}, now},
				"another method":   {with(func(b []byte) []byte { b[endBytes] = 'q'; return b }), Of{"session", "a"}, now},
				"cut":              {with(func(b []byte) []byte { return b[1:] }), Of{"session", "a"}, now},
			} {
				if method, err := Check(c.receipt, c.of, c.at); !errors.Is(err, ErrNotValid) || method != "" {
					t.Errorf("%s: %q, %v", what, method, err)
				}
			}
		})
	}
}

// Another KEK is another server.
func TestReceiptOfAnotherServer(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32))
	receipt, _, err := New(Of{"session", "a"}, "password", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("cd", 32))
	if _, err := Check(receipt, Of{"session", "a"}, time.Now()); !errors.Is(err, ErrNotValid) {
		t.Errorf("err = %v", err)
	}
}
