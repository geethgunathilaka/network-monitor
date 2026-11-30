package ui

// The card that lists which apps are using the internet. It is shown on request only.

import (
	"image"
	"image/color"
	"math"
)

// AppsShown is how many apps the card lists.
const AppsShown = 7

// AppsRow is one app, with the figures already formatted.
type AppsRow struct{ Name, Down, Up, Today string }

// AppsData is what the card shows: rows, or a message while reading or after a failure.
type AppsData struct {
	Rows    []AppsRow
	Message string
	Footer  string
}

// RenderApps draws the card (with its shadow margin) at the given scale.
func RenderApps(d AppsData, s float64) *image.RGBA {
	m := PopupMargin * s
	cw := 340 * s
	rowH := 19 * s
	ch := 92*s + AppsShown*rowH
	img := image.NewRGBA(image.Rect(0, 0, int(math.Ceil(cw+2*m)), int(math.Ceil(ch+2*m))))
	x0, y0, x1, y1 := m, m, m+cw, m+ch
	softShadow(img, x0, y0, x1, y1, 14*s, m*0.9, 3*s)
	fillRoundRect(img, x0, y0, x1, y1, 14*s, Dark)
	strokeRoundRect(img, x0, y0, x1, y1, 14*s, 1*s, color.RGBA{255, 255, 255, 40})

	fTitle := face(true, 13*s)
	fHead := face(false, 9.5*s)
	fName := face(true, 11*s)
	fNum := face(false, 11*s)
	left, right := x0+14*s, x1-14*s
	downR, upR := right-124*s, right-62*s // right edges of the number columns

	drawText(img, fTitle, left, y0+19*s, "Apps using the internet", Cream)
	drawText(img, face(false, 16*s), right-8*s, y0+17*s, "×", Muted)
	end := func(f func(string) float64, x, cy float64, t string, c color.RGBA, fc bool) {
		face := fNum
		if !fc {
			face = fHead
		}
		drawText(img, face, x-f(t), cy, t, c)
	}
	numW := func(t string) float64 { return textWidth(fNum, t) }
	headW := func(t string) float64 { return textWidth(fHead, t) }

	hy := y0 + 40*s
	drawText(img, fHead, left, hy+10*s, "App", Muted)
	span := "Last 15 minutes"
	drawText(img, fHead, (downR-50*s+upR)/2-headW(span)/2, hy, span, Muted)
	end(headW, downR, hy+10*s, "↓ Download", Muted, false)
	end(headW, upR, hy+10*s, "↑ Upload", Muted, false)
	end(headW, right, hy+10*s, "Today", Muted, false)
	fillRoundRect(img, left, hy+19*s, right, hy+20*s, 0.5*s, color.RGBA{255, 255, 255, 38})

	y := hy + 22*s
	if d.Message != "" {
		for i, line := range wrap(fNum, d.Message, right-left, 3) {
			drawText(img, fNum, left, y+14*s+float64(i)*rowH, line, Cream)
		}
	}
	for i, r := range d.Rows {
		if i == AppsShown || d.Message != "" {
			break
		}
		cy := y + float64(i)*rowH + rowH/2
		name := fit(func(t string) float64 { return textWidth(fName, t) }, r.Name, downR-60*s-left)
		drawText(img, fName, left, cy, name, Cream)
		end(numW, downR, cy, r.Down, Cream, true)
		end(numW, upR, cy, r.Up, Cream, true)
		end(numW, right, cy, r.Today, Muted, true)
	}
	drawText(img, fHead, left, y1-13*s, fit(headW, d.Footer, right-left), Muted)
	return img
}
