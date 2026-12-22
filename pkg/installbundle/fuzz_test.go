package installbundle

import "testing"

// What Decode accepts is complete and survives another round.
func FuzzDecode(f *testing.F) {
	raw, err := Encode(Bundle{Server: "server.example:443", PAT: "plt_a.b", ServerKey: "k"})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Add(Prefix + "e30")
	f.Fuzz(func(t *testing.T, raw string) {
		b, err := Decode(raw)
		if err != nil {
			return
		}
		again, err := Encode(*b)
		if err != nil {
			t.Fatal(err)
		}
		if back, err := Decode(again); err != nil || *back != *b {
			t.Fatalf("%+v became %+v: %v", b, back, err)
		}
	})
}
