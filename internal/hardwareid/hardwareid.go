// Package hardwareid says whether two hosts run on the same machine, by what
// their firmware tells. It is a hint: hosts report these values themselves.
// See docs/design/machine-identity.md.
package hardwareid

import (
	"encoding/hex"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Values tell a machine. What is empty is not known.
type Values struct {
	// UUID is that of the firmware (SMBIOS) or the Mac, as the system shows it.
	UUID string
	// Serial is that of a physical machine; that of a virtual one can be its
	// server's.
	Serial string
	// Model has the vendor in front: serial numbers are unique for one only.
	Model string
}

// Clean returns what counts of the values that a host reported.
func Clean(id, serial, vendor, model string, virtual bool) Values {
	v := Values{UUID: cleanUUID(id), Model: strings.TrimSpace(known(vendor) + " " + known(model))}
	if !virtual && !IsVirtual(v.Model) {
		v.Serial = known(serial)
	}
	return v
}

// maxLen is far more than firmware has.
const maxLen = 128

// known returns s, or "" if it stands for no value.
func known(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	low := strings.ToLower(s)
	if len(s) > maxLen || strings.Trim(low, low[:min(1, len(low))]+" .-") == "" || slices.Contains(placeholders, low) {
		return ""
	}
	return s
}

var placeholders = []string{
	"to be filled by o.e.m.", "to be filled by o.e.m", "default string", "system serial number", "system manufacturer",
	"system product name", "chassis serial number", "base board serial number", "not specified", "not applicable",
	"not available", "none", "n/a", "na", "unknown", "invalid", "empty", "oem", "o.e.m.", "serial", "serial number",
	"0123456789", "123456789", "1234567890", "12345678", "1234567",
}

// The model names of virtual machines.
var virtualModels = []string{
	"virtual", "vmware", "qemu", "kvm", "bochs", "xen", "hvm domu", "openstack", "bhyve", "parallels", "nutanix", "proxmox",
	"google compute engine", "amazon ec2", "alibaba cloud ecs", "droplet", "cloudstack", "rhev", "ovirt",
}

// IsVirtual says whether model, with its vendor in front, is that of a virtual
// machine. The clouds rent physical ones too, which AWS calls *.metal.
func IsVirtual(model string) bool {
	model = strings.ToLower(model)
	return !strings.HasSuffix(model, ".metal") && slices.ContainsFunc(virtualModels, func(m string) bool { return strings.Contains(model, m) })
}

// The value of boards whose vendor set none.
var boardDefault = uuid.MustParse("03000200-0400-0500-0006-000700080009")

func cleanUUID(s string) string {
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil || id == boardDefault || swapped(id) == boardDefault {
		return ""
	}
	if digits := hex.EncodeToString(id[:]); strings.Trim(digits, digits[:1]) == "" {
		return ""
	}
	return id.String()
}

// swapped has the bytes of the first three groups the other way round.
func swapped(id uuid.UUID) uuid.UUID {
	slices.Reverse(id[0:4])
	slices.Reverse(id[4:6])
	slices.Reverse(id[6:8])
	return id
}

// Spellings returns the two ways to write a UUID: systems read the first three
// groups in either byte order from firmware before SMBIOS 2.6. The first is id.
func Spellings(id string) (string, string) {
	u, err := uuid.Parse(id)
	if err != nil {
		return id, id
	}
	return u.String(), swapped(u).String()
}

// Relation of two machines.
type Relation int

// Unknown: a value is missing, which says nothing.
const (
	Unknown Relation = iota
	Same
	Different
)

// Compare goes by the UUID. If one has none, model and serial number count.
func (v Values) Compare(o Values) Relation {
	switch {
	case v.UUID != "" && o.UUID != "":
		a, b := Spellings(o.UUID)
		return relation(v.UUID == a || v.UUID == b)
	case v.hasSerial() && o.hasSerial():
		return relation(v.Serial == o.Serial && v.Model == o.Model)
	}
	return Unknown
}

func (v Values) hasSerial() bool { return v.Serial != "" && v.Model != "" }

func relation(same bool) Relation {
	if same {
		return Same
	}
	return Different
}

// Key is the same for all hosts of a machine that Compare can tell, but for one
// with a UUID and one without. "" is not known.
func (v Values) Key() string {
	switch {
	case v.UUID != "":
		a, b := Spellings(v.UUID)
		return min(a, b)
	case v.hasSerial():
		return v.Model + "\n" + v.Serial
	}
	return ""
}
