package notify

import "testing"

func TestSystemsAreWrittenAsInTheWebUI(t *testing.T) {
	for platform, want := range map[string]string{"opencloudos": "OpenCloudOS", "almalinux": "AlmaLinux", "ubuntu": "Ubuntu", "": "Linux"} {
		if got := OSName(platform, "linux"); got != want {
			t.Errorf("%q = %q, want %q", platform, got, want)
		}
	}
	if got := OSName("", ""); got != "" {
		t.Errorf("an unknown system = %q", got)
	}
}
