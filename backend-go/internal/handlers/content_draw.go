package handlers

// Tạo bài tự động — vẽ ảnh: ghép ảnh sản phẩm với tiêu đề theo vài kiểu bố cục, và vẽ chữ mở đầu cho video.
// Việc này chạy trên máy chủ lúc không ai mở trình duyệt nên phông chữ được nhúng sẵn (Be Vietnam Pro, giấy phép OFL ở fonts/OFL.txt).

import (
	"bytes"
	_ "embed"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

//go:embed fonts/BeVietnamPro-ExtraBold.ttf
var fontBoldTTF []byte

//go:embed fonts/BeVietnamPro-SemiBold.ttf
var fontSemiTTF []byte

var (
	fontBold = sync.OnceValue(func() *opentype.Font { return mustFont(fontBoldTTF) })
	fontSemi = sync.OnceValue(func() *opentype.Font { return mustFont(fontSemiTTF) })
)

func mustFont(b []byte) *opentype.Font {
	f, err := opentype.Parse(b)
	if err != nil {
		panic(err)
	}
	return f
}

var contentRatios = map[string][2]int{"1:1": {1080, 1080}, "4:5": {1080, 1350}, "9:16": {1080, 1920}}

// contentStyles: plain = giữ nguyên ảnh; các kiểu còn lại có tiêu đề. collage cần từ 2 ảnh.
var contentStyles = []string{"plain", "overlay", "panel", "frame", "collage"}

// drawable bỏ ký tự phông không có (emoji...) để không hiện ô vuông trên ảnh
func drawable(f *opentype.Font, s string) string {
	var buf sfnt.Buffer
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if i, err := f.GlyphIndex(&buf, r); err != nil || i == 0 {
			return -1
		}
		return r
	}, norm.NFC.String(s))
	return strings.Join(strings.Fields(s), " ")
}

type artText struct {
	face  font.Face
	lines []string
	size  float64
	lineH int
}

func (b artText) height() int { return b.lineH * len(b.lines) }

func textWidth(f font.Face, s string) int { return font.MeasureString(f, s).Ceil() }

// wrapText xuống dòng theo từ; wide = có từ dài hơn cả dòng
func wrapText(f font.Face, s string, w int) (lines []string, wide bool) {
	line := ""
	for _, word := range strings.Fields(s) {
		next := strings.TrimSpace(line + " " + word)
		if line != "" && textWidth(f, next) > w {
			lines = append(lines, line)
			next = word
		}
		line = next
		wide = wide || textWidth(f, line) > w
	}
	return append(lines, line), wide
}

// fitText chọn cỡ chữ lớn nhất để chữ nằm gọn trong w × h
func fitText(f *opentype.Font, s string, w, h int, big, small float64) artText {
	s = drawable(f, s)
	if s == "" {
		return artText{}
	}
	var b artText
	for size := big; ; size -= 2 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return artText{}
		}
		b = artText{face: face, size: size, lineH: int(size * 1.26)}
		wide := false
		b.lines, wide = wrapText(face, s, w)
		if (!wide && b.height() <= h) || size-2 < small {
			// Cân các dòng: thu hẹp dần khi số dòng chưa tăng, để không còn một chữ lẻ ở dòng cuối
			for k := w * 95 / 100; k > w/2; k -= w / 20 {
				lines, over := wrapText(face, s, k)
				if over || len(lines) > len(b.lines) {
					break
				}
				b.lines = lines
			}
			return b
		}
	}
}

// draw vẽ khối chữ, y là mép trên; center = canh giữa quanh x
func (b artText) draw(dst draw.Image, x, y int, c color.Color, center bool) {
	if b.face == nil {
		return
	}
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: b.face}
	for i, l := range b.lines {
		lx := x
		if center {
			lx -= textWidth(b.face, l) / 2
		}
		d.Dot = fixed.P(lx, y+b.lineH*i+int(b.size*0.98))
		d.DrawString(l)
	}
}

// coverInto cắt ảnh cho đầy khung r
func coverInto(dst draw.Image, r image.Rectangle, src image.Image, mask image.Image) {
	b := src.Bounds()
	k := math.Max(float64(r.Dx())/float64(b.Dx()), float64(r.Dy())/float64(b.Dy()))
	w, h := int(float64(r.Dx())/k), int(float64(r.Dy())/k)
	w, h = max(1, min(w, b.Dx())), max(1, min(h, b.Dy()))
	x := b.Min.X + (b.Dx()-w)/2
	y := b.Min.Y + (b.Dy()-h)*2/5 // chủ thể thường nằm hơi cao hơn giữa ảnh
	crop := image.Rect(x, y, x+w, y+h)
	if mask == nil {
		xdraw.CatmullRom.Scale(dst, r, src, crop, draw.Src, nil)
		return
	}
	tmp := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	xdraw.CatmullRom.Scale(tmp, tmp.Bounds(), src, crop, draw.Src, nil)
	draw.DrawMask(dst, r, tmp, image.Point{}, mask, image.Point{}, draw.Over)
}

func roundMask(w, h int, rad float64) *image.Alpha {
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := math.Max(math.Max(rad-float64(x)-0.5, float64(x)+0.5-(float64(w)-rad)), 0)
			dy := math.Max(math.Max(rad-float64(y)-0.5, float64(y)+0.5-(float64(h)-rad)), 0)
			a := math.Min(1, math.Max(0, rad-math.Hypot(dx, dy)+0.5))
			m.Pix[y*m.Stride+x] = uint8(a * 255)
		}
	}
	return m
}

func parseColor(s string) color.RGBA {
	if n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32); err == nil && len(s) == 7 && s[0] == '#' {
		return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}
	}
	return color.RGBA{5, 150, 105, 255}
}

func inkOn(c color.RGBA) color.Color {
	if 0.299*float64(c.R)+0.587*float64(c.G)+0.114*float64(c.B) > 160 {
		return color.RGBA{17, 24, 39, 255}
	}
	return color.White
}

type postArt struct {
	Style    string
	Photos   []image.Image
	Headline string
	CTA      string
	Color    string
	W, H     int
}

// pill vẽ dòng CTA trong nền bo tròn; trả chiều cao đã dùng
func (a postArt) pill(dst draw.Image, x, y int, bg color.RGBA, center bool) int {
	pad := a.W / 36
	t := fitText(fontSemi(), a.CTA, a.W*3/4, a.W/18, float64(a.W)*0.036, float64(a.W)*0.02)
	if t.face == nil {
		return 0
	}
	w, h := textWidth(t.face, t.lines[0])+pad*2, t.lineH+pad
	if center {
		x -= w / 2
	}
	r := image.Rect(x, y, x+w, y+h)
	draw.DrawMask(dst, r, image.NewUniform(bg), image.Point{}, roundMask(w, h, float64(h)/2), image.Point{}, draw.Over)
	t.lines = t.lines[:1]
	t.draw(dst, x+pad, y+pad/2, inkOn(bg), false)
	return h
}

func (a postArt) render() (*image.RGBA, error) {
	if len(a.Photos) == 0 {
		return nil, errors.New("không có ảnh")
	}
	photo := a.Photos[0]
	if a.Style == "plain" || (drawable(fontBold(), a.Headline) == "" && drawable(fontSemi(), a.CTA) == "") {
		b := photo.Bounds()
		k := math.Min(1, 1600/float64(max(b.Dx(), b.Dy())))
		out := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*k)), max(1, int(float64(b.Dy())*k))))
		xdraw.CatmullRom.Scale(out, out.Bounds(), photo, b, draw.Src, nil)
		return out, nil
	}
	W, H := a.W, a.H
	pad := W / 16
	brand := parseColor(a.Color)
	out := image.NewRGBA(image.Rect(0, 0, W, H))
	draw.Draw(out, out.Bounds(), image.NewUniform(brand), image.Point{}, draw.Src)
	head := func(w, h int) artText {
		return fitText(fontBold(), a.Headline, w, h, float64(W)*0.082, float64(W)*0.036)
	}
	hasCTA := drawable(fontSemi(), a.CTA) != ""
	pillH := 0
	if hasCTA {
		pillH = W / 12
	}
	white := color.RGBA{255, 255, 255, 255}

	switch a.Style {
	case "frame": // nền màu, tiêu đề phía trên, ảnh bo góc
		t := head(W-pad*2, H/4)
		t.draw(out, W/2, pad, inkOn(brand), true)
		top := pad + t.height() + pad*2/3
		bottom := H - pad
		if hasCTA {
			bottom -= pillH + pad/2
		}
		r := image.Rect(pad, top, W-pad, bottom)
		coverInto(out, r, photo, roundMask(r.Dx(), r.Dy(), float64(W)/28))
		if hasCTA {
			a.pill(out, W/2, bottom+pad/2, white, true)
		}
	case "panel", "collage": // ảnh phía trên, dải màu chứa chữ phía dưới
		t := head(W-pad*2, H/4)
		ph := t.height() + pad*2
		if hasCTA {
			ph += pillH + pad/3
		}
		area := image.Rect(0, 0, W, H-ph)
		if a.Style == "collage" && len(a.Photos) > 1 {
			draw.Draw(out, area, image.White, image.Point{}, draw.Src)
			for i, r := range collageCells(area, min(4, len(a.Photos)), W/108) {
				coverInto(out, r, a.Photos[i], nil)
			}
		} else {
			coverInto(out, area, photo, nil)
		}
		y := H - ph + pad*4/5
		t.draw(out, W/2, y, inkOn(brand), true)
		if hasCTA {
			a.pill(out, W/2, y+t.height()+pad/2, white, true)
		}
	default: // overlay: ảnh kín khung, chữ trắng trên nền tối dần
		coverInto(out, out.Bounds(), photo, nil)
		t := head(W-pad*2, H/3)
		block := t.height()
		if hasCTA {
			block += pillH + pad/2
		}
		foot := pad
		if H > W*3/2 {
			foot = H / 6 // Reels / tin che phần dưới
		}
		from := max(0, H-foot-block-H/5)
		for y := from; y < H; y++ {
			k := math.Min(1, float64(y-from)/float64(H/5+1)) * 0.78
			for x := 0; x < W; x++ {
				p := out.Pix[out.PixOffset(x, y):]
				p[0], p[1], p[2] = uint8(float64(p[0])*(1-k)), uint8(float64(p[1])*(1-k)), uint8(float64(p[2])*(1-k))
			}
		}
		y := H - foot - block
		t.draw(out, pad, y, color.White, false)
		if hasCTA {
			a.pill(out, pad, y+t.height()+pad/2, brand, false)
		}
	}
	return out, nil
}

func collageCells(r image.Rectangle, n, gap int) []image.Rectangle {
	mx, my := r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2
	g := gap / 2
	left, right := image.Rect(r.Min.X, r.Min.Y, mx-g, r.Max.Y), image.Rect(mx+g, r.Min.Y, r.Max.X, r.Max.Y)
	split := func(c image.Rectangle) []image.Rectangle {
		return []image.Rectangle{image.Rect(c.Min.X, c.Min.Y, c.Max.X, my-g), image.Rect(c.Min.X, my+g, c.Max.X, c.Max.Y)}
	}
	switch n {
	case 2:
		return []image.Rectangle{left, right}
	case 3:
		return append([]image.Rectangle{left}, split(right)...)
	}
	return append(split(left), split(right)...)
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 88})
	return b.Bytes(), err
}

// hookPNG vẽ câu mở đầu của video trên nền trong suốt: cùng vị trí và kiểu với drawText ở lib/videoStudio.ts
func hookPNG(text string, w, h int) ([]byte, error) {
	t := fitText(fontBold(), text, w*84/100, h*2/5, float64(min(w, h))*0.085, 20)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	top := h*4/5 - t.height()
	edge := image.NewAlpha(img.Bounds())
	for i := 0; i < 24; i++ {
		a := float64(i) * math.Pi / 12
		t.draw(edge, w/2+int(math.Round(math.Cos(a)*t.size*0.1)), top+int(math.Round(math.Sin(a)*t.size*0.1)), color.Opaque, true)
	}
	draw.DrawMask(img, img.Bounds(), image.NewUniform(color.NRGBA{0, 0, 0, 217}), image.Point{}, edge, image.Point{}, draw.Over)
	t.draw(img, w/2, top, color.White, true)
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}
