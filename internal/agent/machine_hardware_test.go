package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"google.golang.org/protobuf/proto"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func wantHardware(t *testing.T, got, want *v2pb.MachineHardware) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseSMBIOS(t *testing.T) {
	system := append([]byte{1, 27, 0, 1, 1, 2, 0, 3}, // vendor, model, version, serial number
		0x44, 0x45, 0x4c, 0x4c, 0x51, 0x00, 0x10, 0x35, 0x80, 0x52, 0xb4, 0xc0, 0x4f, 0x4a, 0x4d, 0x32, 6, 0, 0)
	table := append([]byte{0, 5, 0, 0, 1}, "BIOS vendor\x00\x00"...)
	table = append(table, 2, 4, 0, 2, 0, 0) // a structure without texts
	table = append(table, system...)
	table = append(table, "Dell Inc.\x00PowerEdge R650\x002Q55JM2 \x00\x00"...)
	wantHardware(t, parseSMBIOS(table), &v2pb.MachineHardware{
		Uuid: "4c4c4544-0051-3510-8052-b4c04f4a4d32", Serial: "2Q55JM2", Vendor: "Dell Inc.", Model: "PowerEdge R650",
	})
	for vendor, bit := range map[string]byte{"EDK II": 1 << 4, "SeaBIOS": 0} {
		bios := append([]byte{0, 20, 0, 0, 1, 19: bit}, vendor+"\x00\x00"...)
		if hw := parseSMBIOS(append(bios, table...)); !hw.Virtual || hw.Model != "PowerEdge R650" {
			t.Errorf("the firmware %s of a virtual machine: %v", vendor, hw)
		}
	}
	for cut := range table {
		parseSMBIOS(table[:cut]) // does not panic
	}
}

func TestParseIoreg(t *testing.T) {
	wantHardware(t, parseIoreg(`+-o J314sAP  <class IOPlatformExpertDevice>
    {
      "IOPlatformSerialNumber" = "C02XG0FDH7JY"
      "IOPlatformUUID" = "9E3B2F0A-6B1D-5C44-8F0E-2D1C3B4A5968"
    }`), &v2pb.MachineHardware{Uuid: "9e3b2f0a-6b1d-5c44-8f0e-2d1c3b4a5968", Serial: "C02XG0FDH7JY", Vendor: "Apple Inc."})
}

func TestSysfsHardware(t *testing.T) {
	put := func(t *testing.T, files map[string]string) string {
		root := t.TempDir()
		for name, content := range files {
			path := filepath.Join(root, "sys", name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return root
	}
	pc := map[string]string{
		"class/dmi/id/product_uuid": "4c4c4544-0051-3510-8052-b4c04f4a4d32\n", "class/dmi/id/product_serial": "2Q55JM2\n",
		"class/dmi/id/sys_vendor": "Dell Inc.\n", "class/dmi/id/product_name": "PowerEdge R650\n",
	}
	t.Run("pc", func(t *testing.T) {
		wantHardware(t, sysfsHardware(put(t, pc)), &v2pb.MachineHardware{
			Uuid: "4c4c4544-0051-3510-8052-b4c04f4a4d32", Serial: "2Q55JM2", Vendor: "Dell Inc.", Model: "PowerEdge R650",
		})
	})
	t.Run("board", func(t *testing.T) {
		wantHardware(t, sysfsHardware(put(t, map[string]string{
			"firmware/devicetree/base/serial-number": "10000000abcdef01\x00", "firmware/devicetree/base/model": "Raspberry Pi 5 Model B\x00",
		})), &v2pb.MachineHardware{Serial: "10000000abcdef01", Model: "Raspberry Pi 5 Model B"})
	})
	t.Run("not root", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("needs a user whom the permissions of a file stop")
		}
		root := put(t, pc)
		for _, name := range []string{"product_uuid", "product_serial"} {
			if err := os.Chmod(filepath.Join(root, "sys/class/dmi/id", name), 0); err != nil {
				t.Fatal(err)
			}
		}
		wantHardware(t, sysfsHardware(root), &v2pb.MachineHardware{Vendor: "Dell Inc.", Model: "PowerEdge R650", Missing: hardwareNoPermission})
	})
}
