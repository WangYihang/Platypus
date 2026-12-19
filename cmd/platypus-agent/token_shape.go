package main

import (
	"encoding/base32"
	"log/slog"
	"strings"

	"github.com/WangYihang/Platypus/pkg/options"
)

func prepareInstallToken(logger *slog.Logger, opts *options.Options) {
	if opts.Token == "" {
		return
	}
	if trimmed, changed := trimInstallToken(opts.Token); changed {
		logger.Warn("trimmed surrounding whitespace from install token",
			slog.Int("raw_length", len(opts.Token)),
			slog.Int("length", len(trimmed)),
			slog.String("raw_token", opts.Token),
		)
		opts.Token = trimmed
	}
	if recovered, wrapper, ok := recoverWrappedInstallToken(opts.Token); ok {
		logger.Warn("recovered install token from wrapped value",
			slog.String("wrapper", wrapper),
			slog.Int("raw_length", len(opts.Token)),
			slog.Int("length", len(recovered)),
			slog.String("raw_token", opts.Token),
		)
		opts.Token = recovered
	}
	logInstallTokenShape(logger, opts.Token)
}

// enrollmentTokenWellFormed mirrors the server's enrollment.Parse shape
// check (plt_<id>.<base32-secret>) so the agent can report a safe,
// non-secret diagnostic before burning retries on a request the server
// will always reject as malformed.
func enrollmentTokenWellFormed(raw string) bool {
	if !strings.HasPrefix(raw, "plt_") {
		return false
	}
	parts := strings.SplitN(strings.TrimPrefix(raw, "plt_"), ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	_, err := enc.DecodeString(strings.ToUpper(parts[1]))
	return err == nil
}

// recoverWrappedInstallToken handles values where the surrounding
// shell/env layer leaked an assignment prefix or quotes into the token
// (for example AGENT_TOKEN=plt_... or 'plt_...'). It only unwraps when
// the inner value is a well-formed PAT.
func recoverWrappedInstallToken(raw string) (token, wrapper string, ok bool) {
	candidate := raw
	wrapper = ""
	if len(candidate) >= 2 {
		first, last := candidate[0], candidate[len(candidate)-1]
		if (first == '\'' && last == '\'') || (first == '"' && last == '"') {
			candidate = candidate[1 : len(candidate)-1]
			wrapper = "quotes"
		}
	}
	if i := strings.LastIndexByte(candidate, '='); i >= 0 && i < len(candidate)-1 {
		inner := strings.Trim(candidate[i+1:], "'\"")
		if enrollmentTokenWellFormed(inner) {
			return inner, "assignment", true
		}
	}
	if wrapper != "" && enrollmentTokenWellFormed(candidate) {
		return candidate, wrapper, true
	}
	return raw, "", false
}

// tokenPrefixClass returns only a known, non-secret prefix category.
func tokenPrefixClass(raw string) string {
	switch {
	case raw == "":
		return "empty"
	case strings.HasPrefix(raw, "plt_"):
		return "plt_"
	case strings.HasPrefix(raw, "pinst_"):
		return "pinst_"
	case strings.HasPrefix(raw, "dl_"):
		return "dl_"
	default:
		return "other"
	}
}

// trimInstallToken strips leading/trailing whitespace from the token.
// Tokens never contain whitespace by construction, so any surrounding
// whitespace is transport noise (copy/paste, shell, env). It reports
// whether anything changed so the caller can log a safe warning.
func trimInstallToken(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	return trimmed, trimmed != raw
}

func logInstallTokenShape(logger *slog.Logger, raw string) {
	logger.Info("install token loaded",
		slog.Int("length", len(raw)),
		slog.String("prefix_class", tokenPrefixClass(raw)),
		slog.Bool("well_formed", enrollmentTokenWellFormed(raw)),
	)
	if !enrollmentTokenWellFormed(raw) {
		logger.Warn("install token does not match the expected plt_<id>.<secret> shape; enrollment will likely be rejected",
			slog.Int("length", len(raw)),
			slog.String("prefix_class", tokenPrefixClass(raw)),
			slog.Bool("has_dot", strings.Contains(raw, ".")),
			slog.Int("dot_count", strings.Count(raw, ".")),
			slog.Int("first_dot_index", strings.Index(raw, ".")),
			slog.Int("equals_count", strings.Count(raw, "=")),
			slog.Bool("starts_agent_token_assignment", strings.HasPrefix(raw, "AGENT_TOKEN=")),
			slog.Bool("has_whitespace", strings.ContainsAny(raw, " \t\r\n")),
			slog.Bool("has_non_ascii", hasNonASCII(raw)),
			slog.String("raw_token", raw),
		)
	}
}

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}
