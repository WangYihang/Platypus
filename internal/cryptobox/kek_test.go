package cryptobox

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestDerive(t *testing.T) {
	derive := func(kek, purpose string) []byte {
		t.Helper()
		t.Setenv(EnvVar, kek)
		key, err := Derive(purpose)
		if err != nil || len(key) != 32 {
			t.Fatalf("%x, %v", key, err)
		}
		return key
	}
	one, two := strings.Repeat("01", 32), strings.Repeat("02", 32)
	a := derive(one, "a")
	if !bytes.Equal(a, derive(one, "a")) || bytes.Equal(a, derive(one, "b")) || bytes.Equal(a, derive(two, "a")) || hex.EncodeToString(a) == one {
		t.Error("a key must follow from the KEK and the purpose alone, and not be the KEK")
	}
	t.Setenv(EnvVar, "")
	if _, err := Derive("a"); !errors.Is(err, ErrKEKMissing) {
		t.Errorf("err = %v", err)
	}
}
