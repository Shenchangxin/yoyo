// main_test.go 锁住两张图的尺寸、整幅不透明，以及编码后是 24 位 BMP。NSIS 不认 32 位。

package main

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/bmp"
)

// testIcon 返回一张半透明的纯色图标，用来检验透明部分会露出底色。
func testIcon() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{0x2A, 0x22, 0x20, 0x80})
		}
	}
	return img
}

// TestArtSizesAndOpaque 锁住侧边图和页眉图的尺寸，并且整幅不透明。
func TestArtSizesAndOpaque(t *testing.T) {
	cases := []struct {
		name string
		img  *image.RGBA
		w, h int
	}{
		{"side", side(testIcon()), sideW, sideH},
		{"header", header(testIcon()), headW, headH},
	}
	for _, c := range cases {
		if got := c.img.Bounds().Size(); got.X != c.w || got.Y != c.h {
			t.Fatalf("%s size %v, want %dx%d", c.name, got, c.w, c.h)
		}
		if !c.img.Opaque() {
			t.Fatalf("%s must be fully opaque", c.name)
		}
	}
}

// TestArtEncodesAs24BitBMP 锁住编码结果是 BMP 头，位深为 24。
func TestArtEncodesAs24BitBMP(t *testing.T) {
	for name, img := range map[string]image.Image{"side": side(testIcon()), "header": header(testIcon())} {
		var buf bytes.Buffer
		if err := bmp.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		b := buf.Bytes()
		if len(b) < 30 || b[0] != 'B' || b[1] != 'M' {
			t.Fatalf("%s: not a BMP", name)
		}
		if bits := int(b[28]) | int(b[29])<<8; bits != 24 {
			t.Fatalf("%s: %d bits per pixel, want 24", name, bits)
		}
	}
}

// TestSideKeepsAccentBar 锁住侧边图底部是赤陶色条，右侧是浅褐竖线。
func TestSideKeepsAccentBar(t *testing.T) {
	img := side(testIcon())
	if got := img.RGBAAt(10, sideH-1); got != amber {
		t.Fatalf("bottom bar %v, want %v", got, amber)
	}
	if got := img.RGBAAt(sideW-1, 10); got != edge {
		t.Fatalf("right edge %v, want %v", got, edge)
	}
}
