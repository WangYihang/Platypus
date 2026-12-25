package joinkey

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/link"
)

func testKey(t *testing.T) *Key {
	t.Helper()
	s, err := link.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	return &Key{ServerKey: link.EncodeServerKey(s.Public), Token: "plt_" + strings.Repeat("a", 20) + "." + strings.Repeat("b", 20)}
}

func TestKey_Text(t *testing.T) {
	k := testKey(t)
	k.Server, k.Addrs = "platypus.example.com:9443", []string{"10.0.0.5:7420"}
	text := k.Text()
	got, err := Parse(" " + text[:30] + "\r\n" + text[30:] + "\n")
	if err != nil || got.Text() != text {
		t.Fatalf("Parse = %+v, %v", got, err)
	}

	bad := func(change func(*Key)) string {
		c := *k
		change(&c)
		return c.Text()
	}
	for name, s := range map[string]string{
		"empty":         "",
		"another token": "pinst_abc",
		"cut":           text[:len(text)-5],
		"token":         bad(func(k *Key) { k.Token = "plt_x.y" }),
		"server key":    bad(func(k *Key) { k.ServerKey = "x" }),
		"server":        bad(func(k *Key) { k.Server = "no port" }),
		"address":       bad(func(k *Key) { k.Addrs = []string{"a b"} }),
		"many":          bad(func(k *Key) { k.Addrs = strings.Split(strings.Repeat("10.0.0.5:1,", 9)+"10.0.0.5:1", ",") }),
	} {
		if _, err := Parse(s); err == nil || len(s) > 0 && strings.Contains(err.Error(), s) {
			t.Errorf("%s: error %v", name, err)
		}
	}
}

func TestKey_SaysNoProject(t *testing.T) {
	b, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(testKey(t).Text(), Prefix))
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil || len(m) != 2 {
		t.Errorf("the key has more than the server's key and the token: %s", b)
	}
}

func TestAddr(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.5": "10.0.0.5:7420", "10.0.0.5:99": "10.0.0.5:99", " gw.example.com ": "gw.example.com:7420",
		"fd00::1": "[fd00::1]:7420", "[fd00::1]:5": "[fd00::1]:5",
		"": "", "a b": "", "10.0.0.5:0": "", "10.0.0.5:x": "", "http://x": "", "fe80::1%eth0": "", "-a": "",
	} {
		if got, err := Addr(in); got != want || (err == nil) != (want != "") {
			t.Errorf("Addr(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestSearch(t *testing.T) {
	k := testKey(t)
	door, other := k.Door(), []byte("another door")
	q, n := Question(door)
	if q2, _ := Question(door); bytes.Equal(q[len(ask):], q2[len(ask):]) {
		t.Error("two questions are the same")
	}
	a := Answer(door, q, 7420)
	if port, ok := Answered(door, n, a); !ok || port != 7420 {
		t.Fatalf("Answered = %d, %v", port, ok)
	}
	if len(a) >= len(q) {
		t.Errorf("the answer has %d bytes, the question %d", len(a), len(q))
	}
	for name, packet := range map[string][]byte{
		"another door":       Answer(other, q, 7420),
		"a changed question": Answer(door, append(bytes.Clone(q[:len(q)-1]), q[len(q)-1]^1), 7420),
		"a short question":   Answer(door, q[:len(q)-1], 7420),
	} {
		if packet != nil {
			t.Errorf("%s is answered", name)
		}
	}
	q2, n2 := Question(door)
	moved := bytes.Clone(a)
	moved[len(say)] ^= 1
	for name, ok := range map[string]bool{
		"an old answer":      second(Answered(door, n2, a)),
		"another port":       second(Answered(door, n, moved)),
		"another door":       second(Answered(other, n, a)),
		"the question":       second(Answered(door, n2, q2)),
		"a stranger's guess": second(Answered(door, n, append([]byte(say), make([]byte, 18)...))),
	} {
		if ok {
			t.Errorf("%s is taken for an answer", name)
		}
	}
}

func second(_ uint16, ok bool) bool { return ok }
