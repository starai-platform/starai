package service

import (
	"strings"
	"unicode/utf8"
)

const nicknameMaxRunes = 64

func nicknameTooLong(nickname string) bool {
	return utf8.RuneCountInString(nickname) > nicknameMaxRunes
}

func samePassword(oldPassword, newPassword string) bool {
	return oldPassword != "" && oldPassword == newPassword
}

func resolveAPITokenName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Default key"
	}
	return name
}
