package resumable

import "testing"

func FuzzParseContinuation(f *testing.F) {
	f.Add([]byte(`{"continuation":{"token":"t","progress":{"done":1,"total":2,"note":"n"}}}`))
	f.Add([]byte(`{"continuation":{"token":"t","progress":{"done":-1,"total":1e400}}}`))
	f.Fuzz(func(t *testing.T, payload []byte) {
		if c, err := ParseContinuation(payload); err != nil && c != nil {
			t.Fatal("a continuation together with an error")
		}
	})
}
