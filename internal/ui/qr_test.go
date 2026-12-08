package ui

import (
	"strings"
	"testing"
)

func TestRenderQRFitsRequestedWidth(t *testing.T) {
	uri := "mexaroot://pair?host=127.0.0.1%3A8750&secret=14d7b1ef9cb8711a27402628b3165ce59a52fe222a5b7fb05286eaf1c885203e"
	out, ok := RenderQR(uri, 52)
	if !ok {
		t.Fatal("RenderQR reported no fit at 52 columns; EC Low must fit there")
	}
	for i, line := range strings.Split(out, "\n") {
		if w := RuneWidth(line); w > 52 {
			t.Fatalf("line %d is %d columns, exceeds the 52-column budget", i, w)
		}
	}
}

func TestRenderQRPrefersStrongestECThatFits(t *testing.T) {
	uri := "mexaroot://pair?host=127.0.0.1%3A8750&secret=14d7b1ef9cb8711a27402628b3165ce59a52fe222a5b7fb05286eaf1c885203e"
	// 61 columns fits EC High but not Highest (61 vs 65), so the renderer
	// must step down exactly one level instead of jumping to Low.
	out, ok := RenderQR(uri, 61)
	if !ok {
		t.Fatal("RenderQR reported no fit at 61 columns")
	}
	if widest(out) != 61 {
		t.Fatalf("got %d columns at width budget 61; expected the EC High rendering", widest(out))
	}
}

func TestRenderQRGivesUpWhenImpossible(t *testing.T) {
	uri := "mexaroot://pair?host=127.0.0.1%3A8750&secret=14d7b1ef9cb8711a27402628b3165ce59a52fe222a5b7fb05286eaf1c885203e"
	if _, ok := RenderQR(uri, 26); ok {
		t.Fatal("RenderQR claimed a fit at 26 columns; no QR encoding of this URI can be that small")
	}
}

func TestRenderQRFallbackIsSmallerThanStrongest(t *testing.T) {
	uri := "mexaroot://pair?host=100.94.205.121%3A8750&secret=1a064457ac228208a81cc81fb2a01d81a3b1528a220484aa12c3d3d4dacfc6c8&tls=954fd1a6eccbe5f913ebc40bc1fd65492c053b18a72e1108a80bb0f94ecabc40"
	strong, okStrong := RenderQR(uri, 100)
	fallback, okFallback := RenderQR(uri, 62)
	if !okStrong || !okFallback {
		t.Fatalf("unexpected misses: strong=%v fallback=%v", okStrong, okFallback)
	}
	if widest(fallback) >= widest(strong) {
		t.Fatalf("fallback rendering (%d cols) should be strictly smaller than the widest-fitting rendering (%d cols)", widest(fallback), widest(strong))
	}
}

func widest(block string) int {
	w := 0
	for _, line := range strings.Split(block, "\n") {
		if n := RuneWidth(line); n > w {
			w = n
		}
	}
	return w
}
