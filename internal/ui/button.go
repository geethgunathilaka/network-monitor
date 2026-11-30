package ui

// The "Check line" button, the "Apps" button and the automatic-checks switch at the
// bottom of the compact meter.

import (
	"image"
	"image/color"
	"math"
)

const (
	buttonSpace = 28 // height the buttons add to the card, at scale 1
	switchWidth = 66
	appsWidth   = 44
)

// CompactButton is where the button sits inside a compact meter image of the given
// bounds. The window code uses it to make just that area clickable.
func CompactButton(card image.Rectangle, s float64) image.Rectangle {
	px := func(v float64) int { return int(math.Round(v * s)) }
	return image.Rect(card.Min.X+px(9), card.Max.Y-px(28), card.Max.X-px(9+switchWidth+6+appsWidth+6), card.Max.Y-px(7))
}

// CompactApps is where the "Apps" button sits, between the other two.
func CompactApps(card image.Rectangle, s float64) image.Rectangle {
	px := func(v float64) int { return int(math.Round(v * s)) }
	right := card.Max.X - px(9+switchWidth+6)
	return image.Rect(right-px(appsWidth), card.Max.Y-px(28), right, card.Max.Y-px(7))
}

// drawApps draws the outlined button that lists the apps using the internet.
func drawApps(img *image.RGBA, s float64) {
	r := CompactApps(img.Bounds(), s)
	x0, y0, x1, y1 := float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)
	strokeRoundRect(img, x0, y0, x1, y1, 6*s, 1.2*s, Clay)
	f := face(true, 10.5*s)
	drawText(img, f, (x0+x1-textWidth(f, "Apps"))/2, (y0+y1)/2, "Apps", Cream)
}

// CompactSwitch is where the automatic-checks switch sits, to the right of the button.
func CompactSwitch(card image.Rectangle, s float64) image.Rectangle {
	px := func(v float64) int { return int(math.Round(v * s)) }
	return image.Rect(card.Max.X-px(9+switchWidth), card.Max.Y-px(28), card.Max.X-px(9), card.Max.Y-px(7))
}

// drawSwitch draws the switch: green with the interval when on, grey when off.
func drawSwitch(img *image.RGBA, s float64, label string, on bool) {
	if label == "" {
		return
	}
	r := CompactSwitch(img.Bounds(), s)
	x0, y0, x1, y1 := float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)
	fill, text := DarkTrack, Cream
	if on {
		fill, text = Green, color.RGBA{0x12, 0x1c, 0x15, 0xff}
	}
	fillRoundRect(img, x0, y0, x1, y1, 6*s, fill)
	f := face(true, 10.5*s)
	drawText(img, f, (x0+x1-textWidth(f, label))/2, (y0+y1)/2, label, text)
}

// drawButton draws the button; busy shows that a check is running.
func drawButton(img *image.RGBA, s float64, label string, busy bool) {
	r := CompactButton(img.Bounds(), s)
	x0, y0, x1, y1 := float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)
	fill, text := Clay, color.RGBA{0x1c, 0x1b, 0x19, 0xff}
	if busy {
		fill, text = DarkTrack, Muted
	}
	fillRoundRect(img, x0, y0, x1, y1, 6*s, fill)
	f := face(true, 11*s)
	drawText(img, f, (x0+x1-textWidth(f, label))/2, (y0+y1)/2, label, text)
}
