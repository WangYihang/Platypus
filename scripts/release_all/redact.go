package main

import (
	"bytes"
	"io"
	"regexp"
	"strings"
)

var secretName = regexp.MustCompile(`(?i)token|secret|password|passphrase|api_?key`)

// secretsOf are the values in an environment that nobody may see.
func secretsOf(environ []string, c command) []string {
	var secrets []string
	if c.token != "" {
		secrets = append(secrets, c.token)
	}
	for _, pair := range environ {
		// A short value is a switch such as "1", or a name.
		if name, value, _ := strings.Cut(pair, "="); secretName.MatchString(name) && len(value) >= 8 && !strings.HasPrefix(value, "/") {
			secrets = append(secrets, value)
		}
	}
	return secrets
}

func redact(text string, secrets []string) string {
	for _, s := range secrets {
		text = strings.ReplaceAll(text, s, "[hidden]")
	}
	return text
}

// redactor passes on whole lines, so that a secret in two pieces is found too.
type redactor struct {
	out     io.Writer
	secrets []string
	rest    []byte
}

func (r *redactor) Write(p []byte) (int, error) {
	r.rest = append(r.rest, p...)
	if end := bytes.LastIndexByte(r.rest, '\n') + 1; end > 0 {
		if _, err := io.WriteString(r.out, redact(string(r.rest[:end]), r.secrets)); err != nil {
			return 0, err
		}
		r.rest = append([]byte(nil), r.rest[end:]...)
	}
	return len(p), nil
}

func (r *redactor) flush() {
	_, _ = io.WriteString(r.out, redact(string(r.rest), r.secrets))
	r.rest = nil
}
