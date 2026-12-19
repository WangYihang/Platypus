package main

import (
	"io"
	"log/slog"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

func TestEnrollmentTokenWellFormed(t *testing.T) {
	good := "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"
	if !enrollmentTokenWellFormed(good) {
		t.Fatal("well-formed sample token rejected")
	}
	for _, bad := range []string{
		"",
		"bad",
		"dl_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa",
		"plt_aaaaaaaaaaaaaaaaaaaa",
		"plt_.aaaaaaaaaaaaaaaaaaaa",
		"plt_aaaaaaaaaaaaaaaaaaaa.",
		"plt_aaaaaaaaaaaaaaaaaaaa.bbbbbbbbbbbbbbbbbbb1",
		good + " ",
	} {
		if enrollmentTokenWellFormed(bad) {
			t.Errorf("malformed token %q accepted", bad)
		}
	}
}

func TestTokenPrefixClassNeverEchoesSecret(t *testing.T) {
	cases := map[string]string{
		"":                           "empty",
		"plt_secret.value":           "plt_",
		"pinst_abc":                  "pinst_",
		"dl_abc":                     "dl_",
		"something-else-with-secret": "other",
	}
	for in, want := range cases {
		if got := tokenPrefixClass(in); got != want {
			t.Errorf("tokenPrefixClass(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTrimInstallToken(t *testing.T) {
	tok := "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"
	if got, changed := trimInstallToken(tok); changed || got != tok {
		t.Fatalf("clean token changed: got=%q changed=%v", got, changed)
	}
	if got, changed := trimInstallToken(" \t" + tok + "\r\n"); !changed || got != tok {
		t.Fatalf("whitespace not trimmed: got=%q changed=%v", got, changed)
	}
}

func TestPrepareInstallTokenTrimsWhitespace(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tok := "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"
	opts := &options.Options{Token: " " + tok + "\n"}
	prepareInstallToken(logger, opts)
	if opts.Token != tok {
		t.Fatalf("Token = %q, want %q", opts.Token, tok)
	}
}

func TestRecoverWrappedInstallToken(t *testing.T) {
	tok := "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"
	cases := []struct {
		raw     string
		want    string
		wrapper string
		ok      bool
	}{
		{"AGENT_TOKEN=" + tok, tok, "assignment", true},
		{"AGENT_TOKEN='" + tok + "'", tok, "assignment", true},
		{"'" + tok + "'", tok, "quotes", true},
		{`"` + tok + `"`, tok, "quotes", true},
		{tok, tok, "", false},
		{"AGENT_TOKEN=not-a-token", "AGENT_TOKEN=not-a-token", "", false},
	}
	for _, tc := range cases {
		got, wrapper, ok := recoverWrappedInstallToken(tc.raw)
		if got != tc.want || wrapper != tc.wrapper || ok != tc.ok {
			t.Errorf("recover(%q) = (%q,%q,%v), want (%q,%q,%v)",
				tc.raw, got, wrapper, ok, tc.want, tc.wrapper, tc.ok)
		}
	}
}

func TestPrepareInstallTokenRecoversAssignment(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tok := "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"
	opts := &options.Options{Token: "AGENT_TOKEN=" + tok}
	prepareInstallToken(logger, opts)
	if opts.Token != tok {
		t.Fatalf("Token = %q, want %q", opts.Token, tok)
	}
}
