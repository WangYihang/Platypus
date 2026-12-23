package pluginbundle

import (
	"reflect"
	"testing"
)

func TestDiffScopes(t *testing.T) {
	old := []CapabilityScope{
		{Family: "log"},
		{Family: "fs.read", Paths: []string{"/etc", "/var/log"}},
		{Family: "exec", Commands: []string{"/usr/bin/id"}},
		{Family: "net.http", Hosts: []string{"a.example"}},
	}
	cases := []struct {
		name     string
		newer    []CapabilityScope
		granted  []CapabilityID
		added    []string
		widened  map[string][]string
		narrowed map[string][]string
	}{
		{
			name:    "identical",
			newer:   old,
			granted: []CapabilityID{CapLog, CapFSRead, CapExec, CapNetHTTP},
		},
		{
			name: "new path widens, dropped path narrows",
			newer: []CapabilityScope{
				{Family: "log"},
				{Family: "fs.read", Paths: []string{"/etc", "/home", "/home"}},
				{Family: "exec", Commands: []string{"/usr/bin/id"}},
				{Family: "net.http", Hosts: []string{"a.example"}},
			},
			granted:  []CapabilityID{CapFSRead},
			widened:  map[string][]string{"fs.read": {"/home"}},
			narrowed: map[string][]string{"fs.read": {"/var/log"}},
		},
		{
			name: "new family is added; dropped ungranted family ignored",
			newer: []CapabilityScope{
				{Family: "log"},
				{Family: "fs.read", Paths: []string{"/etc", "/var/log"}},
				{Family: "process", Commands: []string{"/bin/sh"}},
			},
			granted: []CapabilityID{CapFSRead},
			added:   []string{"process"},
		},
		{
			name: "a glob already covering the entry still widens",
			newer: []CapabilityScope{
				{Family: "log"},
				{Family: "fs.read", Paths: []string{"/etc", "/var/log", "/var/log/syslog"}},
				{Family: "exec", Commands: []string{"/usr/bin/id"}},
				{Family: "net.http", Hosts: []string{"a.example", "b.example"}},
			},
			granted: []CapabilityID{CapFSRead},
			widened: map[string][]string{"fs.read": {"/var/log/syslog"}, "net.http": {"b.example"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := DiffScopes(old, tc.newer, tc.granted)
			if !reflect.DeepEqual(d.AddedFamilies, tc.added) {
				t.Errorf("added = %v, want %v", d.AddedFamilies, tc.added)
			}
			if tc.widened == nil {
				tc.widened = map[string][]string{}
			}
			if tc.narrowed == nil {
				tc.narrowed = map[string][]string{}
			}
			if !reflect.DeepEqual(d.Widened, tc.widened) {
				t.Errorf("widened = %v, want %v", d.Widened, tc.widened)
			}
			if !reflect.DeepEqual(d.Narrowed, tc.narrowed) {
				t.Errorf("narrowed = %v, want %v", d.Narrowed, tc.narrowed)
			}
			if want := len(tc.added) > 0 || len(tc.widened) > 0; d.Widens() != want {
				t.Errorf("Widens() = %v, want %v", d.Widens(), want)
			}
		})
	}
}

func TestDiffScopes_GrantedFamilyDroppedIsNotAdded(t *testing.T) {
	old := []CapabilityScope{{Family: "exec", Commands: []string{"/bin/id"}}}
	d := DiffScopes(old, nil, []CapabilityID{CapExec})
	if d.Widens() || len(d.Narrowed) != 0 {
		t.Errorf("dropping a family: %+v", d)
	}
}

func TestScopesProtoRoundTrip(t *testing.T) {
	in := []CapabilityScope{{Family: "fs.read", Paths: []string{"/etc"}}, {Family: "exec", Commands: []string{"/bin/id"}}}
	if got := ScopesFromProto(ScopesToProto(in)); !reflect.DeepEqual(got, in) {
		t.Errorf("round trip = %+v", got)
	}
}
