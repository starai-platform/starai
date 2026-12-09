package service

import "strings"
import "testing"

func TestCaptchaSVG_answerAbsentFromMarkup(t *testing.T) {
	code := "ABHK"
	svg := captchaSVG(code)
	if strings.Contains(svg, "<text") {
		t.Fatal("captcha svg still contains a text node")
	}
	if strings.Contains(svg, code) {
		t.Fatal("captcha svg contains the answer")
	}
	if !strings.Contains(svg, "<rect") {
		t.Fatal("captcha svg has no drawn glyph")
	}
}
