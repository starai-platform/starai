package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/starai/api/internal/cache"
)

type CaptchaService struct {
	cache *cache.Client
}

func NewCaptchaService(cacheClient *cache.Client) *CaptchaService {
	return &CaptchaService{cache: cacheClient}
}

type CaptchaResult struct {
	ID       string `json:"id"`
	ImageSVG string `json:"image_svg"`
}

const captchaChars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func (s *CaptchaService) Generate(ctx context.Context) (*CaptchaResult, error) {
	code := randomCaptchaCode(4)
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	id := hex.EncodeToString(buf)
	if err := s.cache.SetTemp(ctx, "captcha:"+id, strings.ToLower(code), 5*time.Minute); err != nil {
		return nil, err
	}
	return &CaptchaResult{ID: id, ImageSVG: captchaSVG(code)}, nil
}

func (s *CaptchaService) Verify(ctx context.Context, id, answer string) bool {
	if id == "" || answer == "" {
		return false
	}
	stored, ok := s.cache.GetDelTemp(ctx, "captcha:"+id)
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(stored), strings.TrimSpace(answer))
}

func randomCaptchaCode(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(captchaChars))))
		b.WriteByte(captchaChars[idx.Int64()])
	}
	return b.String()
}

func captchaSVG(code string) string {
	// Glyphs are filled rectangles. The answer stays in the captcha cache and is not written into the markup.
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="40" viewBox="0 0 120 40"><rect width="120" height="40" fill="#f8fafc" rx="6"/>`)
	for i := 0; i < 6; i++ {
		x1, _ := rand.Int(rand.Reader, big.NewInt(120))
		y1, _ := rand.Int(rand.Reader, big.NewInt(40))
		x2, _ := rand.Int(rand.Reader, big.NewInt(120))
		y2, _ := rand.Int(rand.Reader, big.NewInt(40))
		fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#cbd5e1" stroke-width="1"/>`, x1.Int64(), y1.Int64(), x2.Int64(), y2.Int64())
	}
	for i, ch := range code {
		appendCaptchaGlyph(&b, i, captchaGlyphs[ch])
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func appendCaptchaGlyph(b *strings.Builder, index int, rows [7]byte) {
	originX := 8 + index*28
	for y, row := range rows {
		for x := 0; x < 5; x++ {
			if row&(1<<uint(4-x)) == 0 {
				continue
			}
			fmt.Fprintf(b, `<rect x="%d" y="%d" width="3" height="3" fill="#1f2937"/>`, originX+x*4, 6+y*4)
		}
	}
}

var captchaGlyphs = map[rune][7]byte{
	'A': {0b01110, 0b10001, 0b10001, 0b11111, 0b10001, 0b10001, 0b10001},
	'B': {0b11110, 0b10001, 0b10001, 0b11110, 0b10001, 0b10001, 0b11110},
	'C': {0b01110, 0b10001, 0b10000, 0b10000, 0b10000, 0b10001, 0b01110},
	'D': {0b11110, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b11110},
	'E': {0b11111, 0b10000, 0b10000, 0b11110, 0b10000, 0b10000, 0b11111},
	'F': {0b11111, 0b10000, 0b10000, 0b11110, 0b10000, 0b10000, 0b10000},
	'G': {0b01110, 0b10001, 0b10000, 0b10111, 0b10001, 0b10001, 0b01110},
	'H': {0b10001, 0b10001, 0b10001, 0b11111, 0b10001, 0b10001, 0b10001},
	'J': {0b00111, 0b00010, 0b00010, 0b00010, 0b10010, 0b10010, 0b01100},
	'K': {0b10001, 0b10010, 0b10100, 0b11000, 0b10100, 0b10010, 0b10001},
	'L': {0b10000, 0b10000, 0b10000, 0b10000, 0b10000, 0b10000, 0b11111},
	'M': {0b10001, 0b11011, 0b10101, 0b10001, 0b10001, 0b10001, 0b10001},
	'N': {0b10001, 0b11001, 0b10101, 0b10011, 0b10001, 0b10001, 0b10001},
	'P': {0b11110, 0b10001, 0b10001, 0b11110, 0b10000, 0b10000, 0b10000},
	'Q': {0b01110, 0b10001, 0b10001, 0b10001, 0b10101, 0b10010, 0b01101},
	'R': {0b11110, 0b10001, 0b10001, 0b11110, 0b10100, 0b10010, 0b10001},
	'S': {0b01111, 0b10000, 0b10000, 0b01110, 0b00001, 0b00001, 0b11110},
	'T': {0b11111, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100, 0b00100},
	'U': {0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b01110},
	'V': {0b10001, 0b10001, 0b10001, 0b10001, 0b10001, 0b01010, 0b00100},
	'W': {0b10001, 0b10001, 0b10001, 0b10101, 0b10101, 0b10101, 0b01010},
	'X': {0b10001, 0b10001, 0b01010, 0b00100, 0b01010, 0b10001, 0b10001},
	'Y': {0b10001, 0b10001, 0b01010, 0b00100, 0b00100, 0b00100, 0b00100},
	'Z': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b10000, 0b11111},
	'2': {0b01110, 0b10001, 0b00001, 0b00010, 0b00100, 0b01000, 0b11111},
	'3': {0b11110, 0b00001, 0b00001, 0b01110, 0b00001, 0b00001, 0b11110},
	'4': {0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010},
	'5': {0b11111, 0b10000, 0b10000, 0b11110, 0b00001, 0b00001, 0b11110},
	'6': {0b01110, 0b10000, 0b10000, 0b11110, 0b10001, 0b10001, 0b01110},
	'7': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000},
	'8': {0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110},
	'9': {0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00001, 0b01110},
}
