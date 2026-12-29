package operations

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/ipinfo/ipinfotest"
)

// One network is a province of a provider; without the databases, or where they
// have nothing, the first bits of the address.
func TestSignInNetwork(t *testing.T) {
	same := func(a, b string) bool { return signInNetwork(a) == signInNetwork(b) }
	if !same("203.0.113.7", "203.0.7.9") || same("203.0.113.7", "203.1.113.7") || same("203.0.113.7", "2001:db8::1") {
		t.Error("IPv4 by its first 16 bits")
	}
	if !same("2001:db8:1::1", "2001:db8:2::1") || same("2001:db8::1", "2001:db9::1") || !same("::ffff:203.0.113.7", "203.0.7.9") {
		t.Error("IPv6 by its first 32 bits")
	}
	ipinfotest.Install(t, map[string]string{
		"203.0.113.0/24": "中国|浙江省|杭州市|电信|CN", "198.51.100.0/24": "中国|浙江省|宁波市|电信|CN", "192.0.2.0/24": "中国|江苏省|苏州市|电信|CN",
	})
	if !same("203.0.113.7", "198.51.100.9") {
		t.Error("two cities of a province")
	}
	if same("203.0.113.7", "192.0.2.9") {
		t.Error("two provinces")
	}
}
