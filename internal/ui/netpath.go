package ui

// The connection path on the meter: internet provider, router and this PC, joined by a
// line that shows which part is working.

import (
	"image"
	"image/color"
)

// Link is the state of one part of the path.
type Link int

const (
	LinkUnknown Link = iota
	LinkUp
	LinkDown
)

// PathData is the route from the internet to this PC.
type PathData struct {
	ISP      string // provider name
	PublicIP string
	Internet Link
	Line     string // measured line speed, empty when the check list shows it

	RouterIP   string
	RouterPing string // "3 ms"
	Router     Link

	PCName string
	PCIP   string
	WiFi   bool // the PC reaches the router without a cable (dashed line)
}

// pathSize is the height of the path section, divider included, at scale 1.
func pathSize(p PathData) float64 {
	if p.Line == "" {
		return 94
	}
	return 108
}

func linkColor(l Link) color.RGBA {
	switch l {
	case LinkUp:
		return Green
	case LinkDown:
		return Red
	}
	return Muted
}

// connector draws the vertical line between two nodes, dashed for a wireless hop.
func connector(img *image.RGBA, x, y0, y1, s float64, dashed bool, c color.RGBA) {
	if !dashed {
		fillRoundRect(img, x-0.8*s, y0, x+0.8*s, y1, 0.8*s, c)
		return
	}
	for y := y0; y < y1; y += 5 * s {
		fillRoundRect(img, x-0.8*s, y, x+0.8*s, min(y+3*s, y1), 0.8*s, c)
	}
}

// drawPath draws the path between x0 and x1, starting at y.
func drawPath(img *image.RGBA, x0, x1, y, s float64, p PathData) {
	fName := face(true, 11*s)
	fSmall := face(false, 10*s)
	fRight := face(false, 9.5*s)
	fLine := face(true, 10.5*s)
	tx := x0 + 14*s
	cx := x0 + 4*s

	// one node: dot, name, a note on the right, and the address below
	node := func(top float64, name, right string, rc color.RGBA, address string, state Link) {
		cy := top + 7*s
		fillRoundRect(img, cx-4*s, cy-4*s, cx+4*s, cy+4*s, 4*s, linkColor(state))
		rw := textWidth(fRight, right)
		name = fit(func(t string) float64 { return textWidth(fName, t) }, name, x1-tx-rw-8*s)
		drawText(img, fName, tx, cy, name, Cream)
		drawText(img, fRight, x1-rw, cy, right, rc)
		drawText(img, fSmall, tx, top+20*s, address, Muted)
	}

	internetNote, internetColor := "Checking", Muted
	switch p.Internet {
	case LinkUp:
		internetNote, internetColor = "Available", Green
	case LinkDown:
		internetNote, internetColor = "Down", Red
	}
	pc := Link(LinkUp)
	if p.PCIP == "" {
		pc = LinkDown
	}

	isp, router, own := y+4*s, y+48*s, y+78*s
	if p.Line == "" {
		router, own = router-14*s, own-14*s
	}
	connector(img, cx, isp+13*s, router+1*s, s, false, linkColor(p.Internet))
	connector(img, cx, router+13*s, own+1*s, s, p.WiFi, linkColor(p.Router))

	node(isp, p.ISP, internetNote, internetColor, p.PublicIP, p.Internet)
	drawText(img, fLine, tx, isp+34*s, fit(func(t string) float64 { return textWidth(fLine, t) }, p.Line, x1-tx), Cream)
	node(router, "Router", p.RouterPing, Muted, p.RouterIP, p.Router)
	node(own, p.PCName, "This PC", Muted, p.PCIP, pc)
}
