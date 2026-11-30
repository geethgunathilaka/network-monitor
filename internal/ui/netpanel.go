package ui

// The network part of the desktop meter: connection state, live throughput, ping,
// Wi-Fi signal, bandwidth and data used.

import (
	"image"
	"image/color"
	"math"
)

// NetData is what the network panel shows. All figures arrive already formatted.
type NetData struct {
	Status      string // "Online", "Offline 2m 05s", "Slow", "Checking…"
	StatusLevel Level
	Name        string // Wi-Fi name or adapter name

	Down, DownUnit string // live download speed
	Up, UpUnit     string // live upload speed

	Ping      string // "18 ms" or "—"
	PingSub   string // "0% loss · 3 ms jitter"
	PingLevel Level

	WiFi      bool
	Signal    int    // percent, -1 when unknown
	SignalSub string // "-39 dBm · ch 116"

	Link      string // link speed (bandwidth), "600↓ 1134↑ Mbps"
	SpeedTest string // last speed test, empty when none was run
	Today     string // data used today

	Path   *PathData   // connection path; nil hides it
	Checks *ChecksData // recent line checks; nil hides them

	Button string // label of the compact meter button, empty for none
	Busy   bool   // a line check is running

	Switch   string // label of the automatic-checks switch beside the button
	SwitchOn bool
}

// compactNetWidth is the width of the compact card when it shows the network panel.
const compactNetWidth = 214

// signalColor is green for a strong signal, amber for fair and red for weak.
func signalColor(p int) color.RGBA {
	switch {
	case p >= 50:
		return Green
	case p >= 30:
		return Amber
	}
	return Red
}

// valueColor is the text colour of a figure: cream unless something is wrong.
func valueColor(l Level) color.RGBA {
	if l == Warn || l == Alert {
		return LevelColor(l)
	}
	return Cream
}

// signalBars draws four rising bars with their bottom left at x,bottom.
func signalBars(img *image.RGBA, x, bottom, s float64, percent int) {
	lit := 0
	switch {
	case percent >= 75:
		lit = 4
	case percent >= 50:
		lit = 3
	case percent >= 30:
		lit = 2
	case percent > 0:
		lit = 1
	}
	for i := 0; i < 4; i++ {
		h := (4 + 3*float64(i)) * s
		c := DarkTrack
		if i < lit {
			c = signalColor(percent)
		}
		bx := x + float64(i)*5*s
		fillRoundRect(img, bx, bottom-h, bx+3.2*s, bottom, 1*s, c)
	}
}

// fit shortens s with an ellipsis until it is at most maxW wide.
func fit(width func(string) float64, s string, maxW float64) string {
	if width(s) <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 1 {
		r = r[:len(r)-1]
		if t := string(r) + "…"; width(t) <= maxW {
			return t
		}
	}
	return ""
}

// netPanelHeight is the height of the compact network panel.
func netPanelHeight(d NetData, s float64) float64 {
	h := 22.0 + 3*30 + 8
	switch {
	case d.Path != nil:
		h += pathSize(*d.Path)
	case d.SpeedTest != "":
		h += 16
	}
	if d.Checks != nil {
		h += checksHeight
	}
	if d.Button != "" {
		h += buttonSpace
	}
	return h * s
}

// drawNetPanel draws the compact two-column panel between x0 and x1, starting at y.
func drawNetPanel(img *image.RGBA, x0, x1, y, s float64, d NetData) {
	fHead := face(true, 11*s)
	fName := face(false, 10*s)
	fLbl := face(false, 9*s)
	fVal := face(true, 14*s)
	fUnit := face(false, 9.5*s)

	// state line: coloured dot, state, network name on the right
	cy := y + 9*s
	fillRoundRect(img, x0, cy-3.5*s, x0+7*s, cy+3.5*s, 3.5*s, LevelColor(d.StatusLevel))
	drawText(img, fHead, x0+12*s, cy, d.Status, valueColor(d.StatusLevel))
	left := x0 + 12*s + textWidth(fHead, d.Status) + 8*s
	name := fit(func(t string) float64 { return textWidth(fName, t) }, d.Name, x1-left)
	drawText(img, fName, x1-textWidth(fName, name), cy, name, Muted)
	y += 22 * s

	col := [2]float64{x0, x0 + (x1-x0)*0.52}
	colW := [2]float64{col[1] - col[0] - 6*s, x1 - col[1]}
	cell := func(c int, label string) (float64, float64) {
		drawText(img, fLbl, col[c], y+5*s, label, Muted)
		return col[c], y + 19*s
	}
	value := func(c int, x, cy float64, v, unit string, vc color.RGBA) {
		drawText(img, fVal, x, cy, v, vc)
		x += textWidth(fVal, v) + 3*s
		unit = fit(func(t string) float64 { return textWidth(fUnit, t) }, unit, col[c]+colW[c]-x)
		drawText(img, fUnit, x, cy+1*s, unit, Muted)
	}

	x, vy := cell(0, "↓ Download")
	value(0, x, vy, d.Down, d.DownUnit, Cream)
	x, vy = cell(1, "↑ Upload")
	value(1, x, vy, d.Up, d.UpUnit, Cream)
	y += 30 * s

	x, vy = cell(0, "Ping")
	value(0, x, vy, d.Ping, d.PingSub, valueColor(d.PingLevel))
	if d.WiFi {
		x, vy = cell(1, "Wi-Fi signal")
		if d.Signal >= 0 {
			signalBars(img, x, vy+6*s, s, d.Signal)
			value(1, x+23*s, vy, itoa(d.Signal)+"%", d.SignalSub, Cream)
		} else {
			value(1, x, vy, "—", d.SignalSub, Muted)
		}
	} else {
		x, vy = cell(1, "Connection")
		value(1, x, vy, d.SignalSub, "", Cream)
	}
	y += 30 * s

	x, vy = cell(0, "Bandwidth (link)")
	drawText(img, face(true, 11.5*s), x, vy, fit(func(t string) float64 { return textWidth(face(true, 11.5*s), t) }, d.Link, colW[0]+4*s), Cream)
	x, vy = cell(1, "Used today")
	drawText(img, face(true, 12.5*s), x, vy, d.Today, Cream)
	y += 30 * s

	switch {
	case d.Path != nil:
		fillRoundRect(img, x0-2*s, y+2*s, x1+2*s, y+3*s, 0.5*s, color.RGBA{255, 255, 255, 38}) // divider
		drawPath(img, x0, x1, y+6*s, s, *d.Path)
		y += pathSize(*d.Path) * s
	case d.SpeedTest != "":
		drawText(img, face(false, 10*s), x0, y+7*s, d.SpeedTest, Muted)
		y += 16 * s
	}
	if d.Checks != nil {
		fillRoundRect(img, x0-2*s, y+2*s, x1+2*s, y+3*s, 0.5*s, color.RGBA{255, 255, 255, 38}) // divider
		drawChecks(img, x0, x1, y+6*s, s, d.Checks)
	}
}

// RenderBar draws the network figures as one wide pill, for the "bar" meter style.
func RenderBar(d NetData, s float64) *image.RGBA {
	H := 32 * s
	pad := 14 * s
	fLbl := face(false, 11*s)
	fVal := face(true, 12*s)
	type seg struct {
		label, value string
		c            color.RGBA
	}
	segs := []seg{
		{"↓", d.Down + " " + d.DownUnit, Cream},
		{"↑", d.Up + " " + d.UpUnit, Cream},
		{"Ping", d.Ping, valueColor(d.PingLevel)},
	}
	switch {
	case d.WiFi && d.Signal >= 0:
		segs = append(segs, seg{"Wi-Fi", itoa(d.Signal) + "%", signalColor(d.Signal)})
	case !d.WiFi:
		segs = append(segs, seg{"", d.SignalSub, Cream})
	}
	segs = append(segs, seg{"Link", d.Link, Cream}, seg{"Today", d.Today, Cream})
	if d.SpeedTest != "" {
		segs = append(segs, seg{"", d.SpeedTest, Cream})
	}

	w := pad + 12*s + textWidth(fVal, d.Status) + 14*s
	for _, g := range segs {
		w += textWidth(fLbl, g.label) + 4*s + textWidth(fVal, g.value) + 14*s
	}
	W := math.Ceil(w - 14*s + pad)
	img := image.NewRGBA(image.Rect(0, 0, int(W), int(math.Ceil(H))))
	fillRoundRect(img, 0, 0, W, H, H/2, color.RGBA{Dark.R, Dark.G, Dark.B, 238})
	strokeRoundRect(img, 0, 0, W, H, H/2, 1*s, color.RGBA{255, 255, 255, 30})
	cy, x := H/2, pad
	fillRoundRect(img, x, cy-3.5*s, x+7*s, cy+3.5*s, 3.5*s, LevelColor(d.StatusLevel))
	x += 12 * s
	drawText(img, fVal, x, cy, d.Status, valueColor(d.StatusLevel))
	x += textWidth(fVal, d.Status) + 14*s
	for _, g := range segs {
		drawText(img, fLbl, x, cy, g.label, Muted)
		x += textWidth(fLbl, g.label) + 4*s
		drawText(img, fVal, x, cy, g.value, g.c)
		x += textWidth(fVal, g.value) + 14*s
	}
	return img
}
