package agent

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/google/uuid"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// parseSMBIOS reads the system structure (type 1) of an SMBIOS table.
func parseSMBIOS(table []byte) *v2pb.MachineHardware {
	hw := &v2pb.MachineHardware{}
	for len(table) >= 4 {
		kind, size := table[0], int(table[1])
		if size < 4 || size > len(table) {
			break
		}
		s := table[:size]
		// The texts follow, each with a NUL, and one more NUL ends them.
		end := bytes.Index(table[size:], []byte{0, 0})
		if end < 0 {
			break
		}
		texts := strings.Split(string(table[size:size+end]), "\x00")
		text := func(at int) string {
			if n := int(s[at]); n > 0 && n <= len(texts) {
				return strings.TrimSpace(texts[n-1])
			}
			return ""
		}
		if kind == 1 && size >= 8 {
			hw.Vendor, hw.Model, hw.Serial = text(4), text(5), text(7)
			if size >= 24 {
				hw.Uuid = smbiosUUID([16]byte(s[8:24]))
			}
			break
		}
		table = table[size+end+2:]
	}
	return hw
}

// smbiosUUID writes the first three groups as Windows and Linux do.
func smbiosUUID(b [16]byte) string {
	b[0], b[1], b[2], b[3] = b[3], b[2], b[1], b[0]
	b[4], b[5] = b[5], b[4]
	b[6], b[7] = b[7], b[6]
	return uuid.UUID(b).String()
}

var ioregValue = regexp.MustCompile(`"(IOPlatformUUID|IOPlatformSerialNumber)"\s*=\s*"([^"]*)"`)

// parseIoreg reads what ioreg prints of a Mac.
func parseIoreg(out string) *v2pb.MachineHardware {
	hw := &v2pb.MachineHardware{Vendor: "Apple Inc."}
	for _, m := range ioregValue.FindAllStringSubmatch(out, -1) {
		if m[1] == "IOPlatformUUID" {
			hw.Uuid = strings.ToLower(m[2])
		} else {
			hw.Serial = m[2]
		}
	}
	return hw
}
