package bundled

import "testing"

func TestDefaultBuildEmbedsNothing(t *testing.T) {
	if Full {
		t.Skip("full build")
	}
	if Sub("releases") != nil || Sub("geo") != nil {
		t.Fatal("default build should embed no payload")
	}
}
