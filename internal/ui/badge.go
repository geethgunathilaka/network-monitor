package ui

// The taskbar figures: the live download and upload speed in two large lines; the
// Wi-Fi signal, ping and router address; and when there is room the internet
// provider's logo with the public (WAN) address.

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"

	"golang.org/x/image/draw"
)

// BadgeWidth and BadgeHeight are the size of the speed figures at scale 1.
const (
	BadgeWidth  = 56
	BadgeHeight = 40
)

// The providers' website icons; the marks belong to their owners.
//
//go:embed logos/*.png
var logos embed.FS

// providerLogo is the logo of a provider we know, or nil.
func providerLogo(provider string) image.Image {
	p := strings.ToLower(provider)
	var name string
	switch {
	case strings.Contains(p, "dialog"):
		name = "dialog"
	case strings.Contains(p, "sri lanka telecom"), strings.Contains(p, "slt"), strings.Contains(p, "mobitel"):
		name = "slt"
	default:
		return nil
	}
	b, err := logos.ReadFile("logos/" + name + ".png")
	if err != nil {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return img
}

// Badge is what goes on the taskbar.
type Badge struct {
	Down, Up string // short figures such as "4.6M"
	Offline  bool
	Provider string     // empty hides the provider block
	Address  string     // public IP
	Link     *BadgeLink // nil hides the signal, ping and router
}

// BadgeLink is this PC's side of the connection.
type BadgeLink struct {
	WiFi       bool
	Signal     int    // Wi-Fi percent, -1 when Windows will not say
	Weak       int    // the percent at which the signal counts as weak
	Ping       string // "12 ms", or "—" without an answer
	Slow       bool
	Router     string // the router's address on this network
	RouterDown bool
}

var (
	badgeGood = color.RGBA{0x7c, 0xe3, 0x9a, 0xff}
	badgeWarn = color.RGBA{0xff, 0xb3, 0x4d, 0xff}
	badgeBad  = color.RGBA{0xff, 0x6b, 0x62, 0xff}
	badgeDim  = color.RGBA{0x55, 0x55, 0x52, 0xff}
)

// sizes at scale 1: the signal bars, the router mark, and the gaps around them
const (
	barsWide, routerWide   = 15.0, 12.0
	linkGap, linkPad       = 7.0, 8.0
	markGap                = 4.0
	linkFont, routerFont   = 10.5, 9.5
	widestPing, widestSign = "999 ms", "100%"
)

// signalWidth is the width at scale s of the bars and percentage, or of "LAN".
func signalWidth(l BadgeLink, s float64) float64 {
	f := face(true, linkFont*s)
	if !l.WiFi {
		return textWidth(f, "LAN")
	}
	return barsWide*s + markGap*s + textWidth(f, widestSign)
}

// linkWidth is the width of the link block at scale s. It allows for the widest
// figures, so the block (and what follows it) does not move as the ping changes.
func linkWidth(l BadgeLink, s float64) float64 {
	f := face(true, linkFont*s)
	ping := textWidth(f, widestPing) + 2*s // digits differ a little in width
	if len(l.Ping) > len(widestPing) {
		ping = textWidth(f, l.Ping)
	}
	top := signalWidth(l, s) + linkGap*s + ping
	low := (routerWide+markGap)*s + textWidth(face(true, routerFont*s), l.Router)
	return math.Max(top, low) + linkPad*s
}

// drawLink draws the block with its left edge at x: signal and ping above, the
// router below.
func drawLink(img *image.RGBA, l BadgeLink, x, s float64) {
	x += linkPad / 2 * s
	f := face(true, linkFont*s)
	top, low := 11*s, 29*s
	if l.WiFi {
		colour := badgeGood
		switch {
		case l.Signal <= l.Weak:
			colour = badgeBad
		case l.Signal < 55:
			colour = badgeWarn
		}
		// four bars, one lit for each quarter of the signal that has begun
		for i := 0; i < 4; i++ {
			c := badgeDim
			if l.Signal > i*25 {
				c = colour
			}
			bx := x + float64(i)*4*s
			fillRoundRect(img, bx, top+5*s-float64(i+1)*2.6*s, bx+3*s, top+5*s, 0.8*s, c)
		}
		percent := "—"
		if l.Signal >= 0 {
			percent = itoa(l.Signal) + "%"
		}
		drawText(img, f, x+(barsWide+markGap)*s, top, percent, Cream)
	} else {
		drawText(img, f, x, top, "LAN", Cream)
	}
	ping := Cream
	switch {
	case l.Ping == "—":
		ping = badgeBad
	case l.Slow:
		ping = badgeWarn
	}
	drawText(img, f, x+signalWidth(l, s)+linkGap*s, top, l.Ping, ping)

	// a little router: two aerials on a box
	mark := color.RGBA{0x8f, 0xc7, 0xff, 0xff}
	if l.RouterDown {
		mark = badgeBad
	}
	fillRoundRect(img, x+2*s, low-6*s, x+3.4*s, low, 0.6*s, mark)
	fillRoundRect(img, x+8.6*s, low-6*s, x+10*s, low, 0.6*s, mark)
	fillRoundRect(img, x, low-1*s, x+routerWide*s, low+5*s, 1.8*s, mark)
	for _, dot := range []float64{2.2, 4.8} {
		fillRoundRect(img, x+dot*s, low+1.2*s, x+(dot+1.6)*s, low+2.8*s, 0.8*s, color.RGBA{0x14, 0x1c, 0x28, 0xff})
	}
	drawText(img, face(true, routerFont*s), x+(routerWide+markGap)*s, low, l.Router, Cream)
}

// providerWidth is the width of the provider block at scale s.
func providerWidth(b Badge, s float64) float64 {
	return math.Max(24*s, textWidth(face(true, 9*s), b.Address)) + 6*s
}

// BadgeSize is the width in pixels of RenderBadge at scale s.
func BadgeSize(b Badge, s float64) int {
	w := BadgeWidth * s
	if b.Link != nil {
		w += linkWidth(*b.Link, s)
	}
	if b.Provider != "" && !b.Offline {
		w += providerWidth(b, s)
	}
	return int(math.Ceil(w))
}

// RenderBadge draws the figures at the given scale.
func RenderBadge(b Badge, s float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, BadgeSize(b, s), int(math.Ceil(BadgeHeight*s))))
	// a trace of paint everywhere, so the whole area takes clicks
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 1
	}
	f := face(true, 15*s)
	left := BadgeWidth * s // where the provider block starts
	if b.Link != nil {
		// shown offline too: the signal and the router tell where the fault is
		drawLink(img, *b.Link, left, s)
		left += linkWidth(*b.Link, s)
	}
	if b.Offline {
		drawText(img, f, 2*s, BadgeHeight*s/2, "Offline", badgeBad)
		return img
	}
	drawText(img, f, 1*s, 11*s, "↓ "+b.Down, badgeGood)
	drawText(img, f, 1*s, 29*s, "↑ "+b.Up, badgeWarn)
	if b.Provider == "" {
		return img
	}
	cx := left + providerWidth(b, s)/2
	if logo := providerLogo(b.Provider); logo != nil {
		side := 24 * s
		at := image.Rect(int(cx-side/2), int(1*s), int(cx+side/2), int(1*s+side))
		draw.CatmullRom.Scale(img, at, logo, logo.Bounds(), draw.Over, nil)
	} else {
		name := face(true, 10*s)
		text := fit(func(t string) float64 { return textWidth(name, t) }, strings.Fields(b.Provider)[0], providerWidth(b, s)-2*s)
		drawText(img, name, cx-textWidth(name, text)/2, 13*s, text, Cream)
	}
	fa := face(true, 9*s)
	drawText(img, fa, cx-textWidth(fa, b.Address)/2, 33*s, b.Address, Cream)
	return img
}
