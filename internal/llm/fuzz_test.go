package llm

import (
	"strings"
	"testing"
)

// The text of a terminal comes from the host: it stays within the limit.
func FuzzExtractFromCast(f *testing.F) {
	f.Add("{\"version\":2}\n[0.1,\"o\",\"\\u001b[31mred\\u001b[0m\"]\n[0.2,\"r\",\"80x24\"]\n")
	f.Add("{}\n[0,\"o\",\"\\u001b\"]\n[0,\"o\",\"]0;title\"]\n[0,\"o\",\"\\u0007$ \"]\n")
	f.Fuzz(func(t *testing.T, cast string) {
		text, err := ExtractFromCast(strings.NewReader(cast))
		if err != nil {
			return
		}
		if len(text) > MaxExtractBytes {
			t.Fatalf("%d bytes", len(text))
		}
		Redact(text)
	})
}
