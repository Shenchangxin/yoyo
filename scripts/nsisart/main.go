// main.go 读 build/appicon.png，按安装器各页要求的尺寸排版后写进 build/windows/nsis/resources。配色取自 genicon 的图标：奶白底、浅褐边线、赤陶强调。

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
)

const (
	// sideW、sideH 是 MUI_WELCOMEFINISHPAGE_BITMAP 要求的尺寸。
	sideW, sideH = 164, 314
	// headW、headH 是 MUI_HEADERIMAGE_BITMAP 要求的尺寸。
	headW, headH = 150, 57
	// accentH 是侧边图底部赤陶色条的高度。
	accentH = 6
)

var (
	paper  = color.RGBA{0xFB, 0xFA, 0xF7, 0xFF}
	edge   = color.RGBA{0xE6, 0xE0, 0xD6, 0xFF}
	amber  = color.RGBA{0xE9, 0x83, 0x5A, 0xFF}
	source = filepath.Join("build", "appicon.png")
	outDir = filepath.Join("build", "windows", "nsis", "resources")
)

// main 读图标，生成侧边图和页眉图，写成 welcome.bmp 和 header.bmp。失败时把错误打到标准错误并以状态 1 退出。
func main() {
	icon, err := readPNG(source)
	if err != nil {
		fatal(err)
	}
	for name, img := range map[string]image.Image{
		"welcome.bmp": side(icon),
		"header.bmp":  header(icon),
	} {
		dst := filepath.Join(outDir, name)
		if err := writeBMP(dst, img); err != nil {
			fatal(err)
		}
		fmt.Println("wrote", dst)
	}
}

// side 排欢迎页和完成页的侧边图：奶白底，右侧一条浅褐竖线，图标居中偏上，底部一条赤陶色条。
// icon 缩到 112 像素放进去。
func side(icon image.Image) *image.RGBA {
	dst := canvas(sideW, sideH)
	fill(dst, image.Rect(sideW-1, 0, sideW, sideH), edge)
	fill(dst, image.Rect(0, sideH-accentH, sideW, sideH), amber)
	const size = 112
	place(dst, icon, image.Rect((sideW-size)/2, 72, (sideW+size)/2, 72+size))
	return dst
}

// header 排页眉图：奶白底，图标靠右。页眉图在安装页顶部，标题文字由 NSIS 画在左边。
// icon 缩到 44 像素放进去。
func header(icon image.Image) *image.RGBA {
	dst := canvas(headW, headH)
	const size = 44
	x := headW - size - 8
	place(dst, icon, image.Rect(x, (headH-size)/2, x+size, (headH+size)/2))
	return dst
}

// canvas 返回 w×h 的不透明奶白画布。BMP 编码器只有在整幅不透明时才写 24 位。
func canvas(w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(dst, dst.Bounds(), paper)
	return dst
}

// fill 用不透明的 c 填满 dst 里的 r。
func fill(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	draw.Draw(dst, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

// place 把 icon 缩放后盖到 dst 的 r 上。图标的圆角透明部分会露出底色。
func place(dst *image.RGBA, icon image.Image, r image.Rectangle) {
	xdraw.CatmullRom.Scale(dst, r, icon, icon.Bounds(), xdraw.Over, nil)
}

// readPNG 读一张 PNG。
func readPNG(path string) (image.Image, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	img, err := png.Decode(fh)
	if err != nil {
		return nil, fmt.Errorf("nsisart: decode %s: %w", path, err)
	}
	return img, nil
}

// writeBMP 把 img 写成 BMP，目录不存在就先建。
func writeBMP(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	fh, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := bmp.Encode(fh, img); err != nil {
		_ = fh.Close()
		return err
	}
	return fh.Close()
}

// fatal 把错误写到标准错误并以状态 1 退出。
func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
