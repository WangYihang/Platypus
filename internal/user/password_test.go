package user_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/user"
)

func TestCheckNewPassword(t *testing.T) {
	for _, c := range []struct {
		plain, name string
		shortest    int
		want        error
	}{
		// Characters count, not bytes.
		{"", "ada", 8, user.ErrPasswordTooShort},
		{"七个字的密码啊", "ada", 8, user.ErrPasswordTooShort},
		{"八个字的密码可以", "ada", 8, nil},
		{"tea-Kettle4", "ada", 12, user.ErrPasswordTooShort},
		{"tea-Kettle42", "ada", 12, nil},
		{strings.Repeat("ab7-", 18), "ada", 12, nil},
		{strings.Repeat("ab7-", 18) + "x", "ada", 12, user.ErrPasswordTooLong},
		{strings.Repeat("一二三四五", 5), "ada", 12, user.ErrPasswordTooLong},
		// Of the list, in any case; as a whole, not a part.
		{"password", "ada", 8, user.ErrPasswordCommon},
		{"PassWord123", "ada", 8, user.ErrPasswordCommon},
		{"123456789012", "ada", 12, user.ErrPasswordCommon},
		{"password-of-the-tea-kettle", "ada", 12, nil},
		// The name and the product.
		{"zzzzzzzzzzzzzzzz", "ada", 12, user.ErrPasswordGuessable},
		{"Marguerite.H", "marguerite.h", 12, user.ErrPasswordGuessable},
		{"marguerite-2026", "Marguerite", 12, user.ErrPasswordGuessable},
		{"adaadaadaada", "ada", 12, user.ErrPasswordGuessable},
		{"Platypus2026!", "ada", 12, user.ErrPasswordGuessable},
		{"platypusplatypus", "ada", 12, user.ErrPasswordGuessable},
		{"platypus-tea-kettle", "ada", 12, nil},
		{"4815162342-77", "ada", 12, nil},
		{"tea-kettle-42", "", 12, nil},
	} {
		if err := user.CheckNewPassword(c.plain, c.name, c.shortest); !errors.Is(err, c.want) {
			t.Errorf("CheckNewPassword(%q, %q, %d) = %v; want %v", c.plain, c.name, c.shortest, err, c.want)
		}
	}
	if err := user.CheckNewPassword("a", "", 12); err.Error() != "the password must have at least 12 characters" {
		t.Error(err)
	}
	if h, err := user.HashNewPassword("tea-Kettle42", "ada", 12); err != nil || !user.VerifyPassword(h, "tea-Kettle42") {
		t.Error(h, err)
	}
	if _, err := user.HashNewPassword("password1234", "ada", 12); !errors.Is(err, user.ErrPasswordCommon) {
		t.Error(err)
	}
}

// The search stops at the first line after the password, so the list must be
// sorted, and in the form in which passwords are compared.
func TestCommonPasswordsAreSorted(t *testing.T) {
	b, err := os.ReadFile("common-passwords.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for s := bufio.NewScanner(z); s.Scan(); {
		all = append(all, s.Text())
		if s.Text() != user.FoldPassword(s.Text()) {
			t.Fatalf("%q is not folded", s.Text())
		}
	}
	if len(all) < 100000 || !slices.IsSorted(all) {
		t.Errorf("%d passwords, sorted: %v", len(all), slices.IsSorted(all))
	}
	for _, p := range []string{all[0], all[len(all)-1]} {
		if err := user.CheckNewPassword(p, "", 8); err == nil {
			t.Errorf("%q is allowed", p)
		}
	}
}

func BenchmarkCheckNewPassword(b *testing.B) {
	for b.Loop() {
		_ = user.CheckNewPassword("zebra-crossing-42", "ada", 12)
	}
}
