package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type Rect struct {
	X, Y, W, H int
}

func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

type Canvas struct {
	Img   *image.Gray
	W, H  int
	fonts map[int]font.Face
	ttf   *opentype.Font
}

func NewCanvas(w, h int, fontPath string) (*Canvas, error) {
	ttf, err := loadTTF(fontPath)
	if err != nil {
		return nil, err
	}
	c := &Canvas{
		Img:   image.NewGray(image.Rect(0, 0, w, h)),
		W:     w,
		H:     h,
		fonts: map[int]font.Face{},
		ttf:   ttf,
	}
	c.Clear(255)
	return c, nil
}

func loadTTF(custom string) (*opentype.Font, error) {
	candidates := []string{}
	if custom != "" {
		candidates = append(candidates, custom)
	}
	candidates = append(candidates,
		// Kindle Paperwhite 1 built-in Chinese & Unicode fonts
		"/mnt/us/shuku/font.ttf",
		"/mnt/us/extensions/shuku/bin/font.ttf",
		"/usr/java/lib/fonts/STSongMedium.ttf",
		"/usr/java/lib/fonts/MHeiM18030_E.ttf",
		"/usr/java/lib/fonts/Code2000.ttf",
		"/usr/java/lib/fonts/Caecilia_LT_65_Medium.ttf",
		// Windows desktop preview fonts
		`C:\Windows\Fonts\simhei.ttf`,
		`C:\Windows\Fonts\simsun.ttc`,
		`C:\Windows\Fonts\msyh.ttc`,
		`C:\Windows\Fonts\arial.ttf`,
	)
	var lastErr error
	for _, p := range candidates {
		b, err := os.ReadFile(p)
		if err != nil {
			lastErr = err
			continue
		}
		if f, err := opentype.Parse(b); err == nil {
			return f, nil
		}
		if col, err := opentype.ParseCollection(b); err == nil && col.NumFonts() > 0 {
			if f, err := col.Font(0); err == nil {
				return f, nil
			}
		}
	}
	return nil, fmt.Errorf("未找到可用字体（请将中文字体放至 font.ttf）: %v", lastErr)
}

func (c *Canvas) face(size int) font.Face {
	if f, ok := c.fonts[size]; ok {
		return f
	}
	f, err := opentype.NewFace(c.ttf, &opentype.FaceOptions{
		Size:    float64(size),
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	c.fonts[size] = f
	return f
}

func (c *Canvas) Clear(gray uint8) {
	for i := range c.Img.Pix {
		c.Img.Pix[i] = gray
	}
}

func (c *Canvas) Invert() {
	for i, v := range c.Img.Pix {
		c.Img.Pix[i] = 255 - v
	}
}

func (c *Canvas) ReloadFont(fontPath string) error {
	ttf, err := loadTTF(fontPath)
	if err != nil {
		return err
	}
	c.ttf = ttf
	c.fonts = map[int]font.Face{}
	return nil
}

func (c *Canvas) FillRect(r Rect, gray uint8) {
	x0, y0 := r.X, r.Y
	x1, y1 := r.X+r.W, r.Y+r.H
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > c.W {
		x1 = c.W
	}
	if y1 > c.H {
		y1 = c.H
	}
	for y := y0; y < y1; y++ {
		off := y * c.Img.Stride
		for x := x0; x < x1; x++ {
			c.Img.Pix[off+x] = gray
		}
	}
}

func (c *Canvas) StrokeRect(r Rect, thick int, gray uint8) {
	c.FillRect(Rect{r.X, r.Y, r.W, thick}, gray)
	c.FillRect(Rect{r.X, r.Y + r.H - thick, r.W, thick}, gray)
	c.FillRect(Rect{r.X, r.Y, thick, r.H}, gray)
	c.FillRect(Rect{r.X + r.W - thick, r.Y, thick, r.H}, gray)
}

func (c *Canvas) HLine(x, y, w, thick int, gray uint8) {
	c.FillRect(Rect{x, y, w, thick}, gray)
}

func (c *Canvas) Measure(text string, size int) int {
	f := c.face(size)
	if f == nil {
		return len([]rune(text)) * size
	}
	return font.MeasureString(f, text).Ceil()
}

// DrawText draws text with top-left baseline offset at (x, y).
func (c *Canvas) DrawText(x, y int, text string, size int, gray uint8) {
	f := c.face(size)
	if f == nil {
		return
	}
	m := f.Metrics()
	d := &font.Drawer{
		Dst:  c.Img,
		Src:  image.NewUniform(color.Gray{Y: gray}),
		Face: f,
		Dot:  fixed.P(x, y+m.Ascent.Ceil()),
	}
	d.DrawString(text)
}

func (c *Canvas) DrawTextCenter(r Rect, text string, size int, gray uint8) {
	w := c.Measure(text, size)
	x := r.X + (r.W-w)/2
	y := r.Y + (r.H-size)/2 - 2
	if x < r.X+4 {
		x = r.X + 4
	}
	c.DrawText(x, y, text, size, gray)
}

func (c *Canvas) DrawTextEllipsis(x, y, maxW int, text string, size int, gray uint8) {
	if c.Measure(text, size) <= maxW {
		c.DrawText(x, y, text, size, gray)
		return
	}
	rs := []rune(text)
	for len(rs) > 1 && c.Measure(string(rs)+"…", size) > maxW {
		rs = rs[:len(rs)-1]
	}
	c.DrawText(x, y, string(rs)+"…", size, gray)
}

func (c *Canvas) DrawButton(r Rect, label string, size int, active bool) {
	if active {
		c.FillRect(r, 20)
		c.DrawTextCenter(r, label, size, 255)
	} else {
		c.FillRect(r, 248)
		c.StrokeRect(r, 2, 40)
		c.DrawTextCenter(r, label, size, 15)
	}
}

var cnWeekdays = []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func formatFullDate(t time.Time) string {
	return fmt.Sprintf("%d年%02d月%02d日 %s", t.Year(), int(t.Month()), t.Day(), cnWeekdays[int(t.Weekday())])
}

func formatShortDateTime(t time.Time) string {
	return fmt.Sprintf("%02d/%02d %02d:%02d", int(t.Month()), t.Day(), t.Hour(), t.Minute())
}

// DrawBatteryIcon draws a crisp e-ink battery icon (width ~30px, height 14px) at (x, y).
func (c *Canvas) DrawBatteryIcon(x, y, pct int, charging bool) {
	body := Rect{x, y, 26, 14}
	c.FillRect(body, 255)
	c.StrokeRect(body, 2, 30)
	// Battery positive terminal nub
	c.FillRect(Rect{x + 26, y + 4, 3, 6}, 30)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	fillW := (20 * pct) / 100
	if pct > 0 && fillW < 2 {
		fillW = 2
	}
	if fillW > 0 {
		shade := uint8(35)
		if charging {
			shade = 90
		}
		c.FillRect(Rect{x + 3, y + 3, fillW, 8}, shade)
	}
}

// WrapParagraph splits a single paragraph into visual lines that fit within maxW pixels.
func (c *Canvas) WrapParagraph(para string, size, maxW int, indent bool) []string {
	para = strings.TrimSpace(para)
	if para == "" {
		return nil
	}
	if indent {
		para = "　　" + para
	}
	f := c.face(size)
	if f == nil {
		return []string{para}
	}
	var lines []string
	var cur []rune
	curW := fixed.Int26_6(0)
	limit := fixed.I(maxW)
	for _, r := range para {
		adv, ok := f.GlyphAdvance(r)
		if !ok {
			adv = fixed.I(size)
		}
		if len(cur) > 0 && curW+adv > limit {
			lines = append(lines, string(cur))
			cur = cur[:0]
			curW = 0
		}
		cur = append(cur, r)
		curW += adv
	}
	if len(cur) > 0 {
		lines = append(lines, string(cur))
	}
	return lines
}

// DrawImageFit decodes JPEG/PNG bytes and draws them centered and scaled inside dst.
func (c *Canvas) DrawImageFit(data []byte, dst Rect) error {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	scaleW := float64(dst.W) / float64(sw)
	scaleH := float64(dst.H) / float64(sh)
	sc := scaleW
	if scaleH < sc {
		sc = scaleH
	}
	nw := int(float64(sw) * sc)
	nh := int(float64(sh) * sc)
	ox := dst.X + (dst.W-nw)/2
	oy := dst.Y + (dst.H-nh)/2

	tmp := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.BiLinear.Scale(tmp, tmp.Bounds(), src, sb, draw.Over, nil)

	for y := 0; y < nh; y++ {
		dy := oy + y
		if dy < 0 || dy >= c.H {
			continue
		}
		rowOff := dy * c.Img.Stride
		for x := 0; x < nw; x++ {
			dx := ox + x
			if dx < 0 || dx >= c.W {
				continue
			}
			i := y*tmp.Stride + x*4
			r, g, b := uint32(tmp.Pix[i]), uint32(tmp.Pix[i+1]), uint32(tmp.Pix[i+2])
			// Standard luma -> 8-bit grayscale
			luma := uint8((299*r + 587*g + 114*b) / 1000)
			c.Img.Pix[rowOff+dx] = luma
		}
	}
	return nil
}
