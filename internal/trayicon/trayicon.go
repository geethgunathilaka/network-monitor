// Package trayicon draws the tray icons: the app's own icon, which shows whether the
// internet is up, and the live speed icon.
package trayicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"sync"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
)

// State picks the colour of the app icon.
type State int

const (
	Unknown State = iota
	Online
	Offline
)

var (
	colText  = color.RGBA{0xff, 0xff, 0xff, 0xff}
	colState = map[State]color.RGBA{
		Unknown: {0x5a, 0x5a, 0x5a, 0xff},
		Online:  {0x0f, 0x6c, 0xbd, 0xff},
		Offline: {0xd9, 0x3a, 0x32, 0xff},
	}
)

// Sizes Windows picks from for the notification area at 100%-300% scaling.
var sizes = []int{16, 20, 24, 32, 40, 48, 64}

var (
	fontOnce sync.Once
	boldFont *opentype.Font
)

func bold() *opentype.Font {
	fontOnce.Do(func() {
		win := os.Getenv("WINDIR")
		if win == "" {
			win = `C:\Windows`
		}
		for _, p := range []string{win + `\Fonts\segoeuib.ttf`, win + `\Fonts\seguisb.ttf`} {
			if b, err := os.ReadFile(p); err == nil {
				if f, err := opentype.Parse(b); err == nil {
					boldFont = f
					return
				}
			}
		}
		boldFont, _ = opentype.Parse(gobold.TTF)
	})
	return boldFont
}

// App returns the app icon (.ico bytes): a down and an up arrow on the state's colour.
func App(state State) []byte {
	var frames []*image.RGBA
	for _, size := range sizes {
		img := image.NewRGBA(image.Rect(0, 0, size, size))
		s := float64(size)
		fillRoundRect(img, 0, 0, s, s, s*0.24, colState[state])
		arrow(img, s*0.32, s, false)
		arrow(img, s*0.68, s, true)
		frames = append(frames, img)
	}
	return encodeICO(frames...)
}

// arrow draws one arrow centred at cx in an icon s pixels square.
func arrow(img *image.RGBA, cx, s float64, up bool) {
	top, bottom, head, half := s*0.18, s*0.82, s*0.3, s*0.19
	for y := 0; y < int(s); y++ {
		for x := 0; x < int(s); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			if py < top || py > bottom {
				continue
			}
			from := bottom - py // distance from the pointed end
			if up {
				from = py - top
			}
			width := s * 0.065 // half the stem
			if from < head {
				width = half * from / head
			}
			blend(img, x, y, colText, math.Max(0, math.Min(1, width-math.Abs(px-cx)+0.5)))
		}
	}
}

func blend(img *image.RGBA, x, y int, c color.RGBA, cov float64) {
	if cov <= 0 || !(image.Point{x, y}.In(img.Rect)) {
		return
	}
	a := float64(c.A) / 255 * cov
	i := img.PixOffset(x, y)
	p := img.Pix[i : i+4 : i+4]
	p[0] = uint8(float64(c.R)*a + float64(p[0])*(1-a))
	p[1] = uint8(float64(c.G)*a + float64(p[1])*(1-a))
	p[2] = uint8(float64(c.B)*a + float64(p[2])*(1-a))
	p[3] = uint8(255*a + float64(p[3])*(1-a))
}

func fillRoundRect(img *image.RGBA, x0, y0, x1, y1, r float64, c color.RGBA) {
	hx, hy := (x1-x0)/2, (y1-y0)/2
	for y := int(y0); y < int(math.Ceil(y1)); y++ {
		for x := int(x0); x < int(math.Ceil(x1)); x++ {
			qx := math.Abs(float64(x)+0.5-(x0+hx)) - (hx - r)
			qy := math.Abs(float64(y)+0.5-(y0+hy)) - (hy - r)
			d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
			blend(img, x, y, c, math.Max(0, math.Min(1, 0.5-d)))
		}
	}
}

func encodeICO(frames ...*image.RGBA) []byte {
	var pngs [][]byte
	for _, f := range frames {
		var b bytes.Buffer
		_ = png.Encode(&b, f)
		pngs = append(pngs, b.Bytes())
	}
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(frames))})
	offset := 6 + 16*len(frames)
	for i, f := range frames {
		w := f.Bounds().Dx()
		dim := uint8(w)
		if w >= 256 {
			dim = 0
		}
		_ = binary.Write(&out, binary.LittleEndian, struct {
			W, H, Colors, Reserved uint8
			Planes, BPP            uint16
			Size, Offset           uint32
		}{dim, dim, 0, 0, 1, 32, uint32(len(pngs[i])), uint32(offset)})
		offset += len(pngs[i])
	}
	for _, p := range pngs {
		out.Write(p)
	}
	return out.Bytes()
}
