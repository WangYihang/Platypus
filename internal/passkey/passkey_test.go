package passkey

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestAddresses(t *testing.T) {
	known := []string{"platypus.example.com:443", "192.0.2.7:9443", "x.trycloudflare.com:443", "old.example.com:8443", FromURL("https://web.example.com/app"), "localhost:9443"}
	for address, want := range map[string]string{
		"platypus.example.com":      "https://platypus.example.com",
		"PLATYPUS.example.com:443":  "https://platypus.example.com",
		"web.example.com":           "https://web.example.com",
		"old.example.com:8443":      "https://old.example.com:8443",
		"old.example.com":           "unknown_address",
		"example.com":               "unknown_address",
		"evil.platypus.example.com": "unknown_address",
		"":                          "unknown_address",
		"localhost:9443":            "unknown_address",
		"192.0.2.7:9443":            "ip_address",
		"[2001:db8::1]":             "ip_address",
		"x.trycloudflare.com":       "quick_tunnel",
	} {
		at, why := Addresses{}.At(known, address)
		if got := at.Origin + string(why); got != want {
			t.Errorf("%q: %s, want %s", address, got, want)
		}
	}
	if at, why := (Addresses{Local: true}).At(nil, "localhost:7331"); at.Origin != "http://localhost:7331" || why != "" {
		t.Errorf("localhost with --dev: %v %s", at, why)
	}
	for _, origin := range []string{"http://platypus.example.com", "https://PLATYPUS.example.com", "https://platypus.example.com:443", "platypus.example.com", "https://user@platypus.example.com", "https://platypus.example.com/"} {
		if _, why := (Addresses{}).fromOrigin(known, origin); why == "" {
			t.Errorf("%s was taken", origin)
		}
	}
	if FromURL("http://web.example.com") != "" {
		t.Error("an address without TLS was taken")
	}
	if got := strings.Join(Addresses{}.Names(known), " "); got != "platypus.example.com old.example.com web.example.com" {
		t.Error(got)
	}
}

func TestChallenge(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32))
	now, b := time.Now(), Binding{Purpose: Confirm, Session: "s1"}
	raw, err := newChallenge(b, "a.example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	text := base64.RawURLEncoding.EncodeToString(raw)
	check := func(text string, b Binding, name string, at time.Duration) bool {
		_, err := checkChallenge(text, b, name, now.Add(at))
		return err == nil
	}
	if !check(text, b, "a.example.com", challengeFor-time.Second) {
		t.Fatal("a good one is refused")
	}
	raw[nonceBytes] ^= 1 // a later end
	for what, ok := range map[string]bool{
		"too old":         check(text, b, "a.example.com", challengeFor),
		"another name":    check(text, b, "b.example.com", 0),
		"another session": check(text, Binding{Confirm, "s2"}, "a.example.com", 0),
		"another purpose": check(text, Binding{Add, "s1"}, "a.example.com", 0),
		"parts moved":     check(text, Binding{Confirm + "a", "s1"}, ".example.com", 0),
		"changed":         check(base64.RawURLEncoding.EncodeToString(raw), b, "a.example.com", 0),
		"no challenge":    check("AAAA", b, "a.example.com", 0),
	} {
		if ok {
			t.Errorf("%s: taken", what)
		}
	}
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("cd", 32))
	if check(text, b, "a.example.com", 0) {
		t.Error("one of another server was taken")
	}
}
