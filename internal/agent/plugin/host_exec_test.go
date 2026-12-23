package plugin

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestResolveMaxOutputBytes(t *testing.T) {
	cases := []struct {
		name string
		in   uint64
		want int
	}{
		{"absent field gets generous default", 0, DefaultMaxOutputBytes},
		{"explicit small limit honoured", 1024, 1024},
		{"explicit limit below hard max honoured", 8 << 20, 8 << 20},
		{"over hard max is clamped", (64 << 20) + 1, hardMaxOutputBytes},
		{"way over hard max is clamped", 1 << 40, hardMaxOutputBytes},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveMaxOutputBytes(c.in); got != c.want {
				t.Errorf("resolveMaxOutputBytes(%d) = %d, want %d", c.in, got, c.want)
			}
		})
	}
}

func TestTailCapture_UnderLimitNotTruncated(t *testing.T) {
	tc := &tailCapture{limit: 100}
	if _, err := tc.Write([]byte("hello world")); err != nil {
		t.Fatal(err)
	}
	if tc.truncated() {
		t.Error("truncated() = true for output below the limit")
	}
	if tc.String() != "hello world" {
		t.Errorf("String() = %q", tc.String())
	}
}

func TestTailCapture_KeepsTailAndFlagsTruncation(t *testing.T) {
	tc := &tailCapture{limit: 10}
	// Write 26 bytes in several small writes, as os/exec's pipe pump
	// would, so the trim path across writes is exercised.
	for _, s := range []string{"abcde", "fghij", "klmno", "pqrst", "uvwxyz"} {
		if _, err := tc.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if !tc.truncated() {
		t.Fatal("truncated() = false; want true after exceeding the limit")
	}
	if got, want := tc.String(), "qrstuvwxyz"; got != want {
		t.Errorf("tail = %q, want %q (the last %d bytes)", got, want, tc.limit)
	}
	if len(tc.buf) > tc.limit {
		t.Errorf("buffer len %d exceeds limit %d", len(tc.buf), tc.limit)
	}
}

func TestTailCapture_SingleWriteLargerThanLimit(t *testing.T) {
	tc := &tailCapture{limit: 4}
	if _, err := tc.Write([]byte("0123456789")); err != nil {
		t.Fatal(err)
	}
	if !tc.truncated() {
		t.Error("truncated() = false; want true")
	}
	if got, want := tc.String(), "6789"; got != want {
		t.Errorf("tail = %q, want %q", got, want)
	}
	if len(tc.buf) > tc.limit {
		t.Errorf("buffer len %d exceeds limit %d", len(tc.buf), tc.limit)
	}
}

func TestTailCapture_ExactLimitNotTruncated(t *testing.T) {
	tc := &tailCapture{limit: 5}
	if _, err := tc.Write([]byte("abcde")); err != nil {
		t.Fatal(err)
	}
	if tc.truncated() {
		t.Error("truncated() = true at exactly the limit")
	}
	if tc.String() != "abcde" {
		t.Errorf("String() = %q", tc.String())
	}
}

// A long run of writes must never let the buffer grow past the limit,
// whatever the total volume — the whole point of the cap.
func TestTailCapture_StaysBounded(t *testing.T) {
	tc := &tailCapture{limit: 1024}
	chunk := bytes.Repeat([]byte("x"), 4096)
	for i := 0; i < 1000; i++ {
		if _, err := tc.Write(chunk); err != nil {
			t.Fatal(err)
		}
		if len(tc.buf) > tc.limit {
			t.Fatalf("buffer len %d exceeds limit %d after %d writes", len(tc.buf), tc.limit, i)
		}
	}
	if !tc.truncated() {
		t.Error("truncated() = false after ~4 MiB through a 1 KiB window")
	}
}

// End-to-end through os/exec, the way hostExec wires it: a command that
// floods stdout past the limit is captured bounded, truncated is set,
// and the kept bytes are the command's tail. This exercises the real
// chunked writes os/exec performs on its pipe.
func TestTailCapture_WithRealCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("sh not found: %v", err)
	}
	// Emit 50000 numbered lines; far more than the 1 KiB window.
	cmd := exec.Command(sh, "-c", "i=0; while [ $i -lt 50000 ]; do echo line$i; i=$((i+1)); done")
	stdout := &tailCapture{limit: 1024}
	stderr := &tailCapture{limit: 1024}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !stdout.truncated() {
		t.Error("stdout truncated() = false; want true")
	}
	if len(stdout.buf) > stdout.limit {
		t.Errorf("stdout buffer len %d exceeds limit %d", len(stdout.buf), stdout.limit)
	}
	// The tail must include the final line and exclude the first.
	got := stdout.String()
	if !strings.Contains(got, "line49999\n") {
		t.Errorf("tail missing the final line; got tail ...%q", lastN(got, 40))
	}
	if strings.Contains(got, "line0\n") {
		t.Error("tail unexpectedly contains the first line")
	}
	// A quiet stderr is neither truncated nor populated.
	if stderr.truncated() || stderr.String() != "" {
		t.Errorf("stderr = %q truncated=%v; want empty/false", stderr.String(), stderr.truncated())
	}
}

func lastN(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func TestSignedExitCode(t *testing.T) {
	for in, want := range map[uint32]int32{0: 0, 1: 1, 259: 259, 0x7fffffff: 2147483647, 0x80131506: -2146233082, 0xffffffff: -1} {
		if got := signedExitCode(int(in)); got != want {
			t.Errorf("exit code %#x is %d, want %d", in, got, want)
		}
	}
	// The end of a process by a signal.
	if got := signedExitCode(-1); got != -1 {
		t.Errorf("-1 is %d", got)
	}
}
