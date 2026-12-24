package hardwareid

import "testing"

func TestCompare(t *testing.T) {
	const id, other = "4c4c4544-0051-3510-8052-b4c04f4a4d32", "4c4c4544-0036-4410-8047-c2c04f334433"
	dell := func(id, serial string) Values { return Clean(id, serial, "Dell Inc.", "PowerEdge R650", false) }
	for name, tc := range map[string]struct {
		a, b Values
		want Relation
	}{
		"same id":                       {dell(id, "2Q55JM2"), dell(id, "other"), Same},
		"other byte order":              {dell(id, ""), dell("44454c4c-5100-1035-8052-b4c04f4a4d32", ""), Same},
		"upper case":                    {dell(id, ""), dell("4C4C4544-0051-3510-8052-B4C04F4A4D32", ""), Same},
		"other id, same serial":         {dell(id, "2Q55JM2"), dell(other, "2Q55JM2"), Different},
		"serial when one has no id":     {dell(id, "2Q55JM2"), dell("", "2Q55JM2"), Same},
		"other serial":                  {dell("", "2Q55JM2"), dell("", "6DBG3D3"), Different},
		"same serial of another vendor": {dell("", "2Q55JM2"), Clean("", "2Q55JM2", "HP", "ProLiant", false), Different},
		"nothing in common":             {dell(id, ""), dell("", "2Q55JM2"), Unknown},
		"no value":                      {Values{}, Values{}, Unknown},
		"serial without a model":        {Clean("", "2Q55JM2", "", "", false), Clean("", "2Q55JM2", "", "", false), Unknown},
	} {
		if got := tc.a.Compare(tc.b); got != tc.want || tc.b.Compare(tc.a) != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
		if keys := tc.a.Key() == tc.b.Key(); tc.a.UUID != "" && tc.b.UUID != "" && keys != (tc.want == Same) {
			t.Errorf("%s: keys %q and %q", name, tc.a.Key(), tc.b.Key())
		}
	}
}

func TestCleanDropsWhatIsNoValue(t *testing.T) {
	for _, id := range []string{
		"", "Not Settable", "00000000-0000-0000-0000-000000000000", "ffffffff-ffff-ffff-ffff-ffffffffffff",
		"03000200-0400-0500-0006-000700080009", "00020003-0004-0005-0006-000700080009",
	} {
		if v := Clean(id, "", "", "", false); v.UUID != "" {
			t.Errorf("uuid %q counts", id)
		}
	}
	for _, serial := range []string{"", " ", "To be filled by O.E.M.", "Default string", "System Serial Number", "0123456789", "0000000", "........", "xxxx", "None"} {
		if v := Clean("", serial, "Dell Inc.", "R650", false); v.Serial != "" {
			t.Errorf("serial number %q counts", serial)
		}
	}
	// An operator can give virtual machines the serial number of the server.
	for _, v := range []Values{
		Clean("", "2Q55JM2", "Dell Inc.", "R650", true), Clean("", "2Q55JM2", "QEMU", "Standard PC", false),
		Clean("", "2Q55JM2", "Microsoft Corporation", "Virtual Machine", false),
	} {
		if v.Serial != "" {
			t.Errorf("the serial number of the virtual machine %q counts", v.Model)
		}
	}
	for model, want := range map[string]bool{
		"Alibaba Cloud Alibaba Cloud ECS": true, "Amazon EC2 t3.micro": true, "Amazon EC2 i3.metal": false, "Dell Inc. R650": false,
	} {
		if got := IsVirtual(model); got != want {
			t.Errorf("%q is a virtual machine: %v, want %v", model, got, want)
		}
	}
	if v := Clean("", " 2Q55JM2 ", "Dell Inc.", "System Product Name", false); v != (Values{Serial: "2Q55JM2", Model: "Dell Inc."}) {
		t.Errorf("got %+v", v)
	}
}
