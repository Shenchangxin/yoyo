// genicon 画出 yoyo 的应用图标：奶白底上，一个暖深褐的细环和一个赤陶渐变的粗环像链环一样交叉扣住，粗环的环孔里是一张小脸。写成各尺寸 PNG、ICO 和 SVG。全部用距离场矢量绘制，没有位图素材。SVG 和位图共用同一组几何常量。不负责安装或打包。在仓库里用 go run ./scripts/genicon 调用。
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// shape 是图标外形：圆角方块、铺满整幅（iOS 要求不透明）、圆形（Android round）。
type shape int

const (
	shapeRounded shape = iota
	shapeFull
	shapeCircle
)

type rgb struct{ r, g, b float64 }

// hex 把 0xRRGGBB 拆成三个通道。
func hex(v uint32) rgb {
	return rgb{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}
}

var (
	paper   = hex(0xFBFAF7)
	edge    = hex(0xE6E0D6)
	ink     = hex(0x2A2220)
	amberHi = hex(0xF7B38C)
	amber   = hex(0xE9835A)
	amberLo = hex(0xCB5A3C)
	blush   = hex(0xFFC3A6)
	white   = hex(0xFFFFFF)
)

// 几何常量，都按单位正方形取值。r1mid、r2mid 是两环的中线半径，gradR 是橙环渐变的半径。
const (
	r1mid = 0.175
	r2mid = 0.215
	gradR = 0.25
)

// ux、uy 是两环圆心连线的方向（斜 25 度），nx、ny 是它朝上的法线。
var (
	ux = math.Cos(25 * math.Pi / 180)
	uy = math.Sin(25 * math.Pi / 180)
	nx = uy
	ny = -ux
)

// geo 是一套几何：两环圆心、环宽、缝宽和脸的中心。大尺寸和小尺寸各一套。
type geo struct {
	c1x, c1y, c2x, c2y float64
	w1, w2, gp         float64
	fcx, fcy           float64
}

// mk 按半间距、环宽、缝宽和脸的偏移生成一套几何，整体在画面里居中。
// 半间距要足够小：圆心连线上，黑环的本体不能落进橙环的缝里，橙环的本体也不能落进黑环的缝里。
func mk(halfSep, w1, w2, gp, faceOff float64) geo {
	c2x := 0.475 + halfSep*ux
	c2y := 0.475 + halfSep*uy
	return geo{
		c1x: 0.475 - halfSep*ux, c1y: 0.475 - halfSep*uy,
		c2x: c2x, c2y: c2y,
		w1: w1, w2: w2, gp: gp,
		fcx: c2x + faceOff*ux, fcy: c2y + faceOff*uy,
	}
}

var (
	gBig   = mk(0.158, 0.05, 0.07, 0.011, 0.03)
	gSmall = mk(0.165, 0.085, 0.105, 0.016, 0.0)
)

// aaw 是抗锯齿带宽，render 按边长设置。
var aaw = 0.002

// tiny 在边长不超过 24 时为真：格子太少放不下眼睛，只画两个扣住的环。render 按边长设置。
var tiny bool

// f 把单位正方形坐标转成 1024 画布上的数字字符串。
func f(v float64) string {
	return strconv.FormatFloat(v*1024, 'f', 1, 64)
}

// buildSVG 用和 sample 相同的常量拼出矢量母版（大尺寸版本）。
// 上半边（圆心连线以上）黑环压在橙环前面，用一块沿圆心连线裁出的多边形限定。
func buildSVG() string {
	g := gBig
	var b strings.Builder
	b.WriteString("<?xml version='1.0' encoding='UTF-8'?><svg viewBox='0 0 1024 1024' xmlns='http://www.w3.org/2000/svg'>")
	fmt.Fprintf(&b, "<defs><linearGradient id='o' gradientUnits='userSpaceOnUse' x1='%s' y1='%s' x2='%s' y2='%s'><stop offset='0' stop-color='#F7B38C'/><stop offset='0.5' stop-color='#E9835A'/><stop offset='1' stop-color='#CB5A3C'/></linearGradient>", f(g.c2x-gradR), f(g.c2y-gradR), f(g.c2x+gradR), f(g.c2y+gradR))
	p1x, p1y := g.c1x-2*ux, g.c1y-2*uy
	p2x, p2y := g.c1x+2*ux, g.c1y+2*uy
	fmt.Fprintf(&b, "<clipPath id='m'><polygon points='%s,%s %s,%s %s,%s %s,%s'/></clipPath></defs>", f(p1x), f(p1y), f(p2x), f(p2y), f(p2x+2*nx), f(p2y+2*ny), f(p1x+2*nx), f(p1y+2*ny))
	b.WriteString("<rect x='3.5' y='3.5' width='1017' height='1017' rx='222' fill='#FBFAF7' stroke='#E6E0D6' stroke-width='7'/>")
	// 黑环，先画在最下面。
	fmt.Fprintf(&b, "<circle cx='%s' cy='%s' r='%s' fill='none' stroke='#2A2220' stroke-width='%s'/>", f(g.c1x), f(g.c1y), f(r1mid), f(g.w1))
	// 橙环：先画一圈奶白的缝，把下面的黑环隔开，再画橙环本体。
	fmt.Fprintf(&b, "<circle cx='%s' cy='%s' r='%s' fill='none' stroke='#FBFAF7' stroke-width='%s'/>", f(g.c2x), f(g.c2y), f(r2mid), f(g.w2+2*g.gp))
	fmt.Fprintf(&b, "<circle cx='%s' cy='%s' r='%s' fill='none' stroke='url(#o)' stroke-width='%s'/>", f(g.c2x), f(g.c2y), f(r2mid), f(g.w2))
	// 脸：腮红、眼睛、嘴。
	for _, s := range []float64{-1, 1} {
		fmt.Fprintf(&b, "<ellipse cx='%s' cy='%s' rx='%s' ry='%s' fill='#FFC3A6' opacity='0.6'/>", f(g.fcx+s*0.085), f(g.fcy+0.05), f(0.025), f(0.016))
		fmt.Fprintf(&b, "<ellipse cx='%s' cy='%s' rx='%s' ry='%s' fill='#2A2220'/>", f(g.fcx+s*0.05), f(g.fcy-0.015), f(0.027), f(0.04))
		fmt.Fprintf(&b, "<circle cx='%s' cy='%s' r='%s' fill='#FFFFFF'/>", f(g.fcx+s*0.05-0.008), f(g.fcy-0.015-0.012), f(0.009))
	}
	fmt.Fprintf(&b, "<path d='M%s %s A%s %s 0 0 0 %s %s' fill='none' stroke='#2A2220' stroke-width='%s' stroke-linecap='round'/>", f(g.fcx-0.03), f(g.fcy+0.035), f(0.03), f(0.03), f(g.fcx+0.03), f(g.fcy+0.035), f(0.011))
	// 上半边：黑环重画在橙环前面，同样先留一圈奶白的缝。
	fmt.Fprintf(&b, "<g clip-path='url(#m)' fill='none'><circle cx='%s' cy='%s' r='%s' stroke='#FBFAF7' stroke-width='%s'/><circle cx='%s' cy='%s' r='%s' stroke='#2A2220' stroke-width='%s'/></g>", f(g.c1x), f(g.c1y), f(r1mid), f(g.w1+2*g.gp), f(g.c1x), f(g.c1y), f(r1mid), f(g.w1))
	b.WriteString("</svg>")
	return b.String()
}

type key struct {
	size int
	sh   shape
}

var cache = map[key][]byte{}

// get 渲染并缓存指定边长和外形的 PNG。
func get(size int, sh shape) []byte {
	k := key{size, sh}
	if b, ok := cache[k]; ok {
		return b
	}
	b := render(size, sh)
	cache[k] = b
	return b
}

// main 写出桌面端、托盘、iOS、Android 图标和各处 SVG。可选目标的父目录不存在时跳过。
func main() {
	root := `.`
	if _, err := os.Stat(`build`); err != nil {
		root = `../..`
	}
	at := func(parts ...string) string {
		return filepath.Join(append([]string{root}, parts...)...)
	}
	svg := []byte(buildSVG())

	mustWrite(at(`build`, `appicon.png`), get(1024, shapeRounded))
	mustWrite(at(`internal`, `desktop`, `assets`, `appicon.png`), get(256, shapeRounded))
	mustWrite(at(`build`, `ios`, `icon.png`), get(1024, shapeFull))
	mustWrite(at(`build`, `windows`, `icon.ico`), packICO(
		get(16, shapeRounded), get(24, shapeRounded), get(32, shapeRounded), get(48, shapeRounded),
		get(64, shapeRounded), get(128, shapeRounded), get(256, shapeRounded),
	))
	// 小尺寸预览，只用来目检，不被任何地方引用。
	if os.Getenv(`GENICON_PREVIEW`) != `` {
		for _, px := range []int{16, 24, 32, 48, 64} {
			mustWrite(at(`tmp`, `icon-preview`, `icon-`+strconv.Itoa(px)+`.png`), get(px, shapeRounded))
		}
		mustWrite(at(`tmp`, `icon-preview`, `master.svg`), svg)
	}
	mustWrite(at(`build`, `appicon.icon`, `Assets`, `wails_icon_vector.svg`), svg)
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

// mustWrite 创建目录并写文件。失败则 panic。
func mustWrite(path string, b []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		panic(err)
	}
}

// writeIfDir 只在父目录已存在时写文件，避免在不存在的平台目录里凭空建文件。
func writeIfDir(path string, b []byte) {
	if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
		return
	}
	mustWrite(path, b)
}

// render 按边长光栅化图标并编码成 PNG。边长不超过 64 时每个方向采样 4 次，否则 3 次。边长不超过 48 时用小尺寸那套几何。
func render(size int, sh shape) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	samples := 3
	if size <= 64 {
		samples = 4
	}
	small := size <= 48
	tiny = size <= 24
	inv := 1.0 / float64(size)
	aaw = 0.5 * inv
	n := float64(samples * samples)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px := (float64(x) + (float64(sx)+0.5)/float64(samples)) * inv
					py := (float64(y) + (float64(sy)+0.5)/float64(samples)) * inv
					c, cov := sample(px, py, sh, small)
					r += c.r * cov
					g += c.g * cov
					b += c.b * cov
					a += cov
				}
			}
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r/a + 0.5), uint8(g/a + 0.5), uint8(b/a + 0.5), uint8(255*a/n + 0.5)})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// sample 返回单位正方形里一点的颜色和外形覆盖。
// 两环的上下关系按圆心连线分两半：连线以上黑环压在橙环前面，连线以下橙环压在黑环前面。
// 两种叠法各自算出完整的颜色，再按点到连线的距离混合，不在同一个点上叠两次，所以分界处没有接缝。
// 圆心连线上两环之间留有余量，两种叠法在分界线上的结果相同。
// small 为真时用更粗、更靠近的小尺寸几何，去掉腮红、高光和嘴，保证 16 到 48 像素仍然清楚。
func sample(x, y float64, sh shape, small bool) (rgb, float64) {
	var d float64
	switch sh {
	case shapeFull:
		d = -1
	case shapeCircle:
		d = circle(x, y, 0.5, 0.5, 0.5)
	default:
		d = roundedBox(x, y, 0.5, 0.5, 0.5, 0.5, 0.22)
	}
	cover := aa(d)
	if cover <= 0 {
		return rgb{}, 0
	}

	// 底板：奶白色。圆角和圆形外形带一圈浅灰细边，放在白色任务栏或网页上也有轮廓。
	bg := paper
	if sh != shapeFull {
		bg = over(edge, paper, aa(d+math.Max(0.007, 2.2*aaw)))
	}

	g := gBig
	eyeDX, eyeRX, eyeRY := 0.05, 0.027, 0.04
	if small {
		g = gSmall
		eyeDX, eyeRX, eyeRY = 0.055, 0.03, 0.045
	}
	ring1 := math.Abs(circle(x, y, g.c1x, g.c1y, r1mid)) - g.w1/2
	ring2 := math.Abs(circle(x, y, g.c2x, g.c2y, r2mid)) - g.w2/2

	// 橙环的斜向三段渐变：浅杏、橙陶、深陶土。
	tt := clamp(((x - (g.c2x - gradR)) + (y - (g.c2y - gradR))) / (4 * gradR))
	var fill rgb
	if tt < 0.5 {
		fill = mixc(amberHi, amber, tt*2)
	} else {
		fill = mixc(amber, amberLo, (tt-0.5)*2)
	}

	// black 直接画黑环；blackTop 先留一圈奶白的缝再画黑环，用在黑环压在橙环前面时。
	black := func(c rgb) rgb { return over(c, ink, aa(ring1)) }
	blackTop := func(c rgb) rgb {
		c = over(c, paper, aa(ring1-g.gp))
		return over(c, ink, aa(ring1))
	}
	// orange 先留一圈奶白的缝，再画橙环本体和环孔里的脸。
	orange := func(c rgb) rgb {
		c = over(c, paper, aa(ring2-g.gp))
		c = over(c, fill, aa(ring2))
		if !small {
			c = over(c, blush, 0.6*aa(ellipse(x, y, g.fcx-0.085, g.fcy+0.05, 0.025, 0.016)))
			c = over(c, blush, 0.6*aa(ellipse(x, y, g.fcx+0.085, g.fcy+0.05, 0.025, 0.016)))
		}
		if tiny {
			return c
		}
		for _, s := range []float64{-1, 1} {
			ex := g.fcx + s*eyeDX
			c = over(c, ink, aa(ellipse(x, y, ex, g.fcy-0.015, eyeRX, eyeRY)))
			if !small {
				c = over(c, white, aa(circle(x, y, ex-0.008, g.fcy-0.027, 0.009)))
			}
		}
		if !small {
			// 嘴：下半圈圆弧，两端各补一个圆头。
			my, mr, mw := g.fcy+0.035, 0.03, 0.011
			arc := aa(math.Abs(circle(x, y, g.fcx, my, mr))-mw/2) * aa(my-y)
			c = over(c, ink, arc)
			c = over(c, ink, aa(circle(x, y, g.fcx-mr, my, mw/2)))
			c = over(c, ink, aa(circle(x, y, g.fcx+mr, my, mw/2)))
		}
		return c
	}

	orangeTop := orange(black(bg))
	blackOver := blackTop(orange(bg))
	m := aa(-((x-g.c1x)*nx + (y-g.c1y)*ny))
	return mixc(orangeTop, blackOver, m), cover
}

// over 按覆盖 a 把 src 叠到 dst 上。
func over(dst, src rgb, a float64) rgb {
	a = clamp(a)
	return rgb{dst.r*(1-a) + src.r*a, dst.g*(1-a) + src.g*a, dst.b*(1-a) + src.b*a}
}

// mixc 在两种颜色之间线性插值。
func mixc(a, b rgb, t float64) rgb {
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

// ellipse 返回点到椭圆的近似有符号距离。
func ellipse(px, py, cx, cy, rx, ry float64) float64 {
	x, y := px-cx, py-cy
	k0 := math.Hypot(x/rx, y/ry)
	k1 := math.Hypot(x/(rx*rx), y/(ry*ry))
	if k1 == 0 {
		return -math.Min(rx, ry)
	}
	return k0 * (k0 - 1) / k1
}

// roundedBox 返回点到圆角矩形的有符号距离。
func roundedBox(px, py, cx, cy, hw, hh, r float64) float64 {
	dx := math.Abs(px-cx) - hw + r
	dy := math.Abs(py-cy) - hh + r
	ox := math.Max(dx, 0)
	oy := math.Max(dy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(dx, dy), 0) - r
}

// circle 返回点到圆的有符号距离。
func circle(px, py, cx, cy, r float64) float64 {
	return math.Hypot(px-cx, py-cy) - r
}

// aa 把有符号距离收成 0 到 1 的覆盖，带宽是 aaw。
func aa(d float64) float64 {
	t := 0.5 - d/aaw
	if t < 0 {
		return 0
	}
	if t > 1 {
		return 1
	}
	return t
}

// clamp 把值夹到 0 和 1。
func clamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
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
