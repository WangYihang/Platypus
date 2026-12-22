package inventory

import (
	"encoding/json"
	"testing"
)

func TestListenerRow(t *testing.T) {
	for raw, want := range map[string]Listener{
		// sys-net-linux before 1.1.0.
		`{"proto":"tcp6","localAddr":"0:0:0:0:0:0:0:0","localPort":22}`: {Protocol: "tcp", Family: "ipv6", Address: "::", Port: 22, Exposure: ExposureAny},
		`{"proto":"tcp6","localAddr":"0:0:0:0:0:0:0:1","localPort":1}`:  {Protocol: "tcp", Family: "ipv6", Address: "::1", Port: 1, Exposure: ExposureLoopback},
		`{"proto":"tcp6","localAddr":"0:0:0:0:0:ffff:7f00:1"}`:          {Protocol: "tcp", Family: "ipv6", Address: "::ffff:127.0.0.1", Exposure: ExposureLoopback},
		`{"proto":"udp","localAddr":"127.0.0.53","localPort":53}`:       {Protocol: "udp", Family: "ipv4", Address: "127.0.0.53", Port: 53, Exposure: ExposureLoopback},
		`{"proto":"udp6","localAddr":"fe80:0:0:0:0:0:0:1"}`:             {Protocol: "udp", Family: "ipv6", Address: "fe80::1", Exposure: ExposureAddress},
		`{"proto":"tcp","localAddr":"10.0.0.7","localPort":80}`:         {Protocol: "tcp", Family: "ipv4", Address: "10.0.0.7", Port: 80, Exposure: ExposureAddress},
		// macOS.
		`{"proto":"tcp46","localAddr":"*","localPort":80}`: {Protocol: "tcp", Family: "ipv6", Address: "*", Port: 80, Exposure: ExposureAny},
		`{"proto":"tcp","localAddr":"??"}`:                 {Protocol: "tcp", Family: "ipv4", Address: "??", Exposure: ExposureAddress},
	} {
		var row listenerRow
		if err := json.Unmarshal([]byte(raw), &row); err != nil {
			t.Fatal(err)
		}
		got := row.listener()
		if got.Owners == nil {
			t.Errorf("%s: owners is null", raw)
		}
		got.Owners = nil
		if g, w := mustJSON(t, got), mustJSON(t, want); g != w {
			t.Errorf("%s\n got %s\nwant %s", raw, g, w)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
