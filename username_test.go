package main

import (
	"strings"
	"testing"
)

func TestUserNamesAreWrittenInASCII(t *testing.T) {
	for name, want := range map[string]string{
		"taro": "taro", "Taro.Yamada-2": "Taro.Yamada-2",
		"山田太郎": "xn--", "Taro山田": "xn--", "たろう.ヤマダー": "xn--", "Jürgen": "xn--", "佐々木": "xn--",
		"김민준": "xn--", "王小明": "xn--", "Иван": "xn--", "สมชาย": "xn--", "पूजा": "xn--", "محمد": "xn--", "Νίκος": "xn--",
		"": "", "山田 太郎": "", "taro yamada": "", "山田　太郎": "", "-taro": "", "-山田": "", "山田\n": "", "a'山": "", "山田$(x)": "",
		strings.Repeat("鬱薔薇", 7): "",
	} {
		s, err := writeUser(name)
		if (err == nil) != (want != "") || !strings.HasPrefix(s, want) || err == nil && (!unixUser.MatchString(s) || !validUser.MatchString(s)) {
			t.Errorf("%q: %q %v", name, s, err)
		}
		if err == nil && readUser(s) != name {
			t.Errorf("%q came back as %q", name, readUser(s))
		}
	}
	if _, err := writeUser("山田 太郎"); err == nil || !strings.Contains(err.Error(), "space") {
		t.Error(err)
	}
	// From somebody else: neither an option for ssh nor something for the terminal.
	for _, s := range []string{"xn--", "xn--a", "xn--99999999", "xn---ssh-", "xn--\x1b"} {
		if got := readUser(s); got != s && !plainUser(got) {
			t.Errorf("%q: %q", s, got)
		}
	}
}
