package trayicon

// The live speed icon: download speed above, upload speed below, both in Mbps.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var (
	colDown = color.RGBA{0x7c, 0xe3, 0x9a, 0xff} // green
	colUp   = color.RGBA{0xff, 0xb3, 0x4d, 0xff} // orange
)

// Speed returns the icon as PNG bytes, size pixels square.
func Speed(size int, down, up string, offline bool) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, drawSpeed(size, down, up, offline))
	return b.Bytes()
}

func drawSpeed(size int, down, up string, offline bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	s := float64(size)
	if offline {
		fillRoundRect(img, 0, 0, s, s, s*0.24, colState[Offline])
		line(img, "OFF", colText, 0, s)
		return img
	}
	fillRoundRect(img, 0, 0, s, s, s*0.16, color.RGBA{0x14, 0x14, 0x13, 0xff})
	line(img, down, colDown, 0, s/2)
	line(img, up, colUp, s/2, s/2)
	return img
}

// line writes txt as large as fits in the full width and the band from top, h high.
func line(img *image.RGBA, txt string, c color.RGBA, top, h float64) {
	s := float64(img.Bounds().Dx())
	f := bold()
	var fc font.Face
	var b fixed.Rectangle26_6
	var w, th float64
	for px := h * 1.5; ; px -= 0.25 {
		fc, _ = opentype.NewFace(f, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingFull})
		b, _ = font.BoundString(fc, txt)
		// digits set the height, so "." alone does not blow the text up
		digits, _ := font.BoundString(fc, "0")
		w = float64(b.Max.X-b.Min.X) / 64
		th = float64(digits.Max.Y-digits.Min.Y) / 64
		if (w <= s*0.98 && th <= h*0.86) || px <= 4 {
			break
		}
		fc.Close()
	}
	defer fc.Close()
	digits, _ := font.BoundString(fc, "0")
	x := (s-w)/2 - float64(b.Min.X)/64
	y := top + (h-th)/2 - float64(digits.Min.Y)/64
	d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: fc,
		Dot: fixed.Point26_6{X: fixed.Int26_6(math.Round(x * 64)), Y: fixed.Int26_6(math.Round(y * 64))}}
	d.DrawString(txt)
}
