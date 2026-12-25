package settings

import (
	"errors"
	"testing"
)

func TestValidateSTUNServers(t *testing.T) {
	for v, ok := range map[string]bool{
		`[]`: true, `["stun.example.com:3478","[2001:db8::1]:3478"]`: true,
		`["stun.example.com"]`: false, `["stun:stun.example.com:3478"]`: false, `[":3478"]`: false, `["a:0"]`: false,
		`["a:1","a:2","a:3","a:4","a:5","a:6"]`: false,
	} {
		if err := validate(KeyPublicAddressSTUNServers, v); (err == nil) != ok || !ok && !errors.Is(err, ErrBadValue) {
			t.Errorf("%s: %v", v, err)
		}
	}
}
