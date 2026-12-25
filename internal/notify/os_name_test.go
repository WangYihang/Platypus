package notify

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestSystemsAreWrittenAsInTheWebUI(t *testing.T) {
	for platform, want := range map[string]string{"opencloudos": "OpenCloudOS", "almalinux": "AlmaLinux", "ubuntu": "Ubuntu", "": "Linux"} {
		if got := osName(storage.HostPresence{OS: "linux", Platform: platform}); got != want {
			t.Errorf("%q = %q, want %q", platform, got, want)
		}
	}
	if got := osName(storage.HostPresence{}); got != "" {
		t.Errorf("an unknown system = %q", got)
	}
}
