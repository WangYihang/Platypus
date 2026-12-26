package signin

import (
	"context"
	"errors"
	"testing"
)

func TestNoProofWithoutAnEdition(t *testing.T) {
	var refused *Refused
	if err := Confirm(context.Background(), nil, "u", "s", "proof"); !errors.As(err, &refused) {
		t.Fatalf("a proof counts without an edition: %v", err)
	}
}
