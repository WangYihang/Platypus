package sentence

import (
	"reflect"
	"testing"
)

func TestText(t *testing.T) {
	text := Of("worse", "It was %s before.", "severity", Word{ID: "high", English: "High"}).
		And(Of("times", "It is the last of %d.", "count", 3))
	if got := text.String(); got != "It was High before. It is the last of 3." {
		t.Errorf("English: %q", got)
	}
	stored, err := Store(text)
	if err != nil || stored != `[{"code":"worse","values":{"severity":"high"}},{"code":"times","values":{"count":"3"}}]` {
		t.Fatalf("stored: %s, %v", stored, err)
	}
	var again Text
	if err := Load(stored, &again); err != nil || len(again) != 2 || !reflect.DeepEqual(again[1].Values, text[1].Values) {
		t.Errorf("loaded: %v, %v", again, err)
	}
	if none, err := Store(Text(nil)); err != nil || none != "" {
		t.Errorf("no text is stored as %q, %v", none, err)
	}
}

func TestAndKeepsTheFirst(t *testing.T) {
	first := Of("a", "A.")
	one, two := first.And(Of("b", "B.")), first.And(Of("c", "C."))
	if one.String() != "A. B." || two.String() != "A. C." || first.String() != "A." {
		t.Errorf("%q, %q, %q", one, two, first)
	}
}
