package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/vector"
)

type shape int

const (
	shapeRounded shape = iota
	shapeFull
	shapeCircle
)

const (
	skyTop        = 0x527FCF
	skyBottom     = 0xA4BFEA
	rim           = 0xAEC6EE
	shadow        = 0x284E9D
	shadowOffset  = 1.6
	shadowSigma   = 2.4
	shadowOpacity = 0.25
)

// 每段依次为两个控制点和终点。闭合轮廓以最后一段的终点为起点。
type contour [][6]float32

var mark = []contour{
	{
		{7, 83, 9, 51, 43, 51},
		{45, 51, 47, 51, 49, 51},
		{56, 36, 61, 17, 76, 17},
		{84, 17, 87, 25, 80, 31},
		{74, 36.14, 70.5, 43, 67, 50},
		{73, 49, 77, 47, 81, 44},
		{84.6, 41.3, 87.9, 45, 85.5, 48.5},
		{81.3, 54.6, 73, 57.5, 63, 58.5},
		{56.5, 72.25, 46, 83, 30, 83},
	},
	// 内环反向绕行，SVG 和光栅化都用非零环绕规则留白。
	{
		{37, 75, 41, 68, 45.3, 59},
		{24, 59, 22.5, 75, 31.5, 75},
	},
}

const (
	radius = 24
	border = 0.6
)

func buildSVG(background bool) []byte {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="1024" height="1024">` + "\n")
	if background {
		fmt.Fprintf(&b, `  <defs>
    <linearGradient id="sky" x1="0" y1="0" x2="0" y2="1">
      <stop stop-color="#%06X"/><stop offset="1" stop-color="#%06X"/>
    </linearGradient>
    <filter id="grain" color-interpolation-filters="sRGB">
      <feTurbulence type="fractalNoise" baseFrequency="4" numOctaves="3" stitchTiles="stitch"/>
      <feColorMatrix type="saturate" values="0"/>
    </filter>
    <filter id="shade" x="-20%%" y="-20%%" width="140%%" height="150%%">
      <feDropShadow dx="0" dy="%g" stdDeviation="%g" flood-color="#%06X" flood-opacity="%g"/>
    </filter>
    <clipPath id="tile"><rect width="100" height="100" rx="%d"/></clipPath>
  </defs>
  <g clip-path="url(#tile)">
    <rect width="100" height="100" fill="url(#sky)"/>
    <rect width="100" height="100" filter="url(#grain)" opacity=".09" fill="url(#sky)"/>
    <rect width="100" height="100" rx="%d" fill="none" stroke="#%06X" stroke-width="%g"/>
  </g>
  <path filter="url(#shade)" `, skyTop, skyBottom, shadowOffset, shadowSigma, shadow, shadowOpacity, radius, radius, rim, 2*border)
	} else {
		b.WriteString(`  <path `)
	}
	b.WriteString(`fill="#FFFFFF" d="`)
	for _, c := range mark {
		last := c[len(c)-1]
		fmt.Fprintf(&b, "M%g %g", last[4], last[5])
		for _, s := range c {
			fmt.Fprintf(&b, "C%g %g %g %g %g %g", s[0], s[1], s[2], s[3], s[4], s[5])
		}
		b.WriteString("Z")
	}
	b.WriteString("\"/>\n</svg>\n")
	return []byte(b.String())
}

// 四分之一圆的三次贝塞尔近似。r 等于半边长时外形为圆。
func roundedSquare(cx, cy, half, r float32) contour {
	x, y := cx-half, cy-half
	u, v := cx+half, cy+half
	k := r * 0.55228475
	return contour{
		{x + r, y, u - r, y, u - r, y},
		{u - r + k, y, u, y + r - k, u, y + r},
		{u, y + r, u, v - r, u, v - r},
		{u, v - r + k, u - r + k, v, u - r, v},
		{u - r, v, x + r, v, x + r, v},
		{x + r - k, v, x, v - r + k, x, v - r},
		{x, v - r, x, y + r, x, y + r},
		{x, y + r - k, x + r - k, y, x + r, y},
	}
}

func mask(size int, paths ...contour) *image.Alpha {
	// 小图也从曲线直接采样，不逐级缩小上一档 PNG。
	n := max(256, size*2)
	img := image.NewAlpha(image.Rect(0, 0, n, n))
	scale := float32(n) / 100
	z := vector.NewRasterizer(n, n)
	for _, c := range paths {
		last := c[len(c)-1]
		z.MoveTo(last[4]*scale, last[5]*scale)
		for _, s := range c {
			z.CubeTo(s[0]*scale, s[1]*scale, s[2]*scale, s[3]*scale, s[4]*scale, s[5]*scale)
		}
		z.ClosePath()
	}
	z.Draw(img, img.Bounds(), image.Opaque, image.Point{})
	dst := image.NewAlpha(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

func tint(rgb uint32) color.RGBA {
	return color.RGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255}
}

// 在轮廓坐标系里只模糊投影，白色笔画仍按目标尺寸单独采样。
func markShadow() *image.Alpha {
	src := mask(100, mark...)
	for _, offset := range []float64{0, shadowOffset} {
		var kernel [17]float64
		const half = len(kernel) / 2
		var sum float64
		for i := range kernel {
			d := (float64(i-half) - offset) / shadowSigma
			kernel[i] = math.Exp(-d * d / 2)
			sum += kernel[i]
		}
		dst := image.NewAlpha(src.Bounds())
		for y := range 100 {
			for x := range 100 {
				var a float64
				for i, weight := range kernel {
					a += float64(src.AlphaAt(x+half-i, y).A) * weight
				}
				// 转置后，下一轮同一维卷积作用于纵轴。
				dst.SetAlpha(y, x, color.Alpha{uint8(math.Round(a / sum))})
			}
		}
		src = dst
	}
	return src
}

func frost(size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	// 固定种子保证构建可复现。小尺寸减弱颗粒，避免干扰笔画。
	rng := rand.New(rand.NewPCG(1, 2))
	grain := min(1, float64(size)/192) * 4.5
	top, bottom := tint(skyTop), tint(skyBottom)
	for y := 0; y < size; y++ {
		t := (float64(y) + 0.5) / float64(size)
		mix := func(a, b uint8) float64 { return float64(a)*(1-t) + float64(b)*t }
		r, g, b := mix(top.R, bottom.R), mix(top.G, bottom.G), mix(top.B, bottom.B)
		for x := 0; x < size; x++ {
			noise := rng.NormFloat64() * grain
			channel := func(c float64) uint8 { return uint8(min(255, max(0, c+noise+0.5))) }
			img.SetRGBA(x, y, color.RGBA{channel(r), channel(g), channel(b), 255})
		}
	}
	return img
}

var shade = markShadow()

func render(size int, sh shape) []byte {
	glass := frost(size)
	blur := image.NewAlpha(glass.Bounds())
	draw.CatmullRom.Scale(blur, blur.Bounds(), shade, shade.Bounds(), draw.Src, nil)
	c := tint(shadow)
	blue := color.NRGBA{c.R, c.G, c.B, uint8(math.Round(255 * shadowOpacity))}
	draw.DrawMask(glass, glass.Bounds(), image.NewUniform(blue), image.Point{}, blur, image.Point{}, draw.Over)
	draw.DrawMask(glass, glass.Bounds(), image.White, image.Point{}, mask(size, mark...), image.Point{}, draw.Over)
	if sh == shapeFull {
		// iOS 要求图标整幅不透明。
		return encodePNG(glass)
	}
	r := float32(radius)
	if sh == shapeCircle {
		r = 50
	}
	dst := image.NewNRGBA(glass.Bounds())
	outer := mask(size, roundedSquare(50, 50, 50, r))
	inner := mask(size, roundedSquare(50, 50, 50-border, r-border))
	draw.DrawMask(dst, dst.Bounds(), image.NewUniform(tint(rim)), image.Point{}, outer, image.Point{}, draw.Src)
	draw.DrawMask(dst, dst.Bounds(), glass, image.Point{}, inner, image.Point{}, draw.Over)
	return encodePNG(dst)
}

func encodePNG(dst image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

type key struct {
	size int
	sh   shape
}

var cache = map[key][]byte{}

func get(size int, sh shape) []byte {
	k := key{size, sh}
	if b, ok := cache[k]; ok {
		return b
	}
	b := render(size, sh)
	cache[k] = b
	return b
}

func main() {
	root := `.`
	if _, err := os.Stat(`build`); err != nil {
		root = `../..`
	}
	at := func(parts ...string) string {
		return filepath.Join(append([]string{root}, parts...)...)
	}
	svg := buildSVG(true)

	mustWrite(at(`build`, `appicon.png`), get(1024, shapeRounded))
	mustWrite(at(`internal`, `desktop`, `assets`, `appicon.png`), get(256, shapeRounded))
	mustWrite(at(`build`, `ios`, `icon.png`), get(1024, shapeFull))
	var frames [][]byte
	for _, px := range []int{256, 128, 96, 80, 64, 60, 48, 40, 36, 32, 24, 20, 16} {
		frames = append(frames, get(px, shapeRounded))
	}
	mustWrite(at(`build`, `windows`, `icon.ico`), packICO(frames...))
	if os.Getenv(`GENICON_PREVIEW`) != `` {
		for _, px := range []int{16, 20, 24, 32, 48, 64} {
			mustWrite(at(`tmp`, `icon-preview`, `icon-`+strconv.Itoa(px)+`.png`), get(px, shapeRounded))
		}
		mustWrite(at(`tmp`, `icon-preview`, `master.svg`), svg)
	}
	// Icon Composer 自行绘制背景和系统圆角。
	mustWrite(at(`build`, `appicon.icon`, `Assets`, `wails_icon_vector.svg`), buildSVG(false))
	writeIfDir(at(`docs`, `brand`, `yoyo.svg`), svg)
	writeIfDir(at(`site`, `favicon.svg`), svg)
	writeIfDir(at(`site-src`, `public`, `favicon.svg`), svg)

	ios := map[string]int{
		`Icon-App-20x20@1x`: 20, `Icon-App-20x20@2x`: 40, `Icon-App-20x20@3x`: 60,
		`Icon-App-29x29@1x`: 29, `Icon-App-29x29@2x`: 58, `Icon-App-29x29@3x`: 87,
		`Icon-App-40x40@1x`: 40, `Icon-App-40x40@2x`: 80, `Icon-App-40x40@3x`: 120,
		`Icon-App-60x60@2x`: 120, `Icon-App-60x60@3x`: 180,
		`Icon-App-76x76@1x`: 76, `Icon-App-76x76@2x`: 152,
		`Icon-App-83.5x83.5@2x`: 167, `Icon-App-1024x1024@1x`: 1024,
	}
	for name, px := range ios {
		writeIfDir(at(`handheld`, `ios`, `Runner`, `Assets.xcassets`, `AppIcon.appiconset`, name+`.png`), get(px, shapeFull))
	}

	density := map[string]int{`mdpi`: 48, `hdpi`: 72, `xhdpi`: 96, `xxhdpi`: 144, `xxxhdpi`: 192}
	for d, px := range density {
		for _, base := range []string{`build`, `handheld`} {
			res := at(base, `android`, `app`, `src`, `main`, `res`, `mipmap-`+d)
			writeIfDir(filepath.Join(res, `ic_launcher.png`), get(px, shapeRounded))
			if base == `build` {
				writeIfDir(filepath.Join(res, `ic_launcher_round.png`), get(px, shapeCircle))
			}
		}
	}
}

func mustWrite(path string, b []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		panic(err)
	}
}

func writeIfDir(path string, b []byte) {
	if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
		return
	}
	mustWrite(path, b)
}

// packICO 把多张 PNG 打成 ICO。宽或高达到 256 时，目录项里的宽高字节写 0。
func packICO(pngs ...[]byte) []byte {
	count := uint16(len(pngs))
	var dir bytes.Buffer
	_ = binary.Write(&dir, binary.LittleEndian, uint16(0))
	_ = binary.Write(&dir, binary.LittleEndian, uint16(1))
	_ = binary.Write(&dir, binary.LittleEndian, count)
	offset := 6 + 16*len(pngs)
	var body bytes.Buffer
	for _, p := range pngs {
		cfg, err := png.DecodeConfig(bytes.NewReader(p))
		if err != nil {
			panic(err)
		}
		w, h := cfg.Width, cfg.Height
		wb, hb := byte(w), byte(h)
		if w >= 256 {
			wb = 0
		}
		if h >= 256 {
			hb = 0
		}
		dir.Write([]byte{wb, hb, 0, 0})
		_ = binary.Write(&dir, binary.LittleEndian, uint16(1))
		_ = binary.Write(&dir, binary.LittleEndian, uint16(32))
		_ = binary.Write(&dir, binary.LittleEndian, uint32(len(p)))
		_ = binary.Write(&dir, binary.LittleEndian, uint32(offset))
		body.Write(p)
		offset += len(p)
	}
	return append(dir.Bytes(), body.Bytes()...)
}
