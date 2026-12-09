package service

import "testing"

func TestNicknameTooLong_over64Runes_rejected(t *testing.T) {
	if nicknameTooLong(stringsRepeat("字", 64)) {
		t.Fatal("64 runes must be accepted")
	}
	if !nicknameTooLong(stringsRepeat("字", 65)) {
		t.Fatal("65 runes must be rejected")
	}
}

func TestSamePassword_equal_rejected(t *testing.T) {
	if !samePassword("secret1", "secret1") {
		t.Fatal("same password must be rejected")
	}
	if samePassword("secret1", "secret2") {
		t.Fatal("different password must be allowed")
	}
}

func TestResolveAPITokenName_empty_isEnglishDefault(t *testing.T) {
	if resolveAPITokenName("  ") != "Default key" {
		t.Fatal("empty name must not stay as 默认密钥")
	}
	if resolveAPITokenName(" 我的密钥 ") != "我的密钥" {
		t.Fatal("explicit name must be kept")
	}
}

func stringsRepeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}
