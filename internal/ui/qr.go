package ui

import (
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// RenderQR returns a terminal QR rendering of uri that fits within width
// display columns, or ok=false when no encoding fits. It walks the error
// correction levels from strongest to weakest (higher EC = bigger QR for the
// same payload) and stops at the first rendering that fits. Every rendered
// line is guaranteed to be <= width columns so a narrow phone terminal can
// never wrap and mangle the code.
func RenderQR(uri string, width int) (string, bool) {
	if width <= 0 {
		width = 80
	}
	for _, ec := range []qrcode.RecoveryLevel{qrcode.Highest, qrcode.High, qrcode.Medium, qrcode.Low} {
		qr, err := qrcode.New(uri, ec)
		if err != nil {
			continue
		}
		out := qr.ToSmallString(false)
		if fitsWidth(out, width) {
			return out, true
		}
	}
	return "", false
}

// fitsWidth reports whether the widest line of a rendered QR block stays
// within width display columns.
func fitsWidth(block string, width int) bool {
	if width <= 0 {
		return true
	}
	for _, line := range strings.Split(block, "\n") {
		if RuneWidth(line) > width {
			return false
		}
	}
	return true
}

// RuneWidth returns the display width of s in terminal columns. QR renderings
// from go-qrcode use only ASCII and Unicode half-block characters, which are
// all single-width, so a rune count is accurate here and cheap.
func RuneWidth(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}
