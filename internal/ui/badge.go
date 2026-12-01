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
	RSSI       int    // Wi-Fi strength in dBm, 0 when unknown
	Ping       string // "12 ms", or "—" without an answer
	Slow       bool
	Loss       int    // percent of pings lost lately, -1 when not known yet
	HighLoss   int    // the loss that counts as bad
	Router     string // the router's address on this network
	RouterDown bool
}

// dbm is the signal strength in dBm and whether it was estimated: Windows maps its
// percentage straight onto -100 to -50 dBm, which stands in when a driver gives no
// reading. It is 0 when nothing is known.
func (l BadgeLink) dbm() (int, bool) {
	switch {
	case l.RSSI < 0:
		return l.RSSI, false
	case l.Signal >= 0:
		return l.Signal/2 - 100, true
	}
	return 0, false
}

// signalLevel is how many bars light up for a signal percentage, the same as on
// the meter: four from 75%, three from 50%, two from 30%, one above nothing.
func signalLevel(percent int) int {
	switch {
	case percent >= 75:
		return 4
	case percent >= 50:
		return 3
	case percent >= 30:
		return 2
	case percent > 0:
		return 1
	}
	return 0
}

var (
	badgeGood = color.RGBA{0x7c, 0xe3, 0x9a, 0xff}
	badgeWarn = color.RGBA{0xff, 0xb3, 0x4d, 0xff}
	badgeBad  = color.RGBA{0xff, 0x6b, 0x62, 0xff}
	badgeDim  = color.RGBA{0x55, 0x55, 0x52, 0xff}
)

// sizes at scale 1: the signal bars, the router mark, and the gaps around them
const (
	barsWide, routerWide     = 15.0, 12.0
	linkGap, linkPad         = 8.0, 8.0
	markGap                  = 4.0
	linkFont, routerFont     = 10.5, 9.5
	widestPing, widestSignal = "999 ms", "-100 dBm"
	widestLoss               = "100% loss"
)

// signalText is "-62 dBm"; "~" marks an estimate.
func signalText(l BadgeLink) string {
	switch v, estimated := l.dbm(); {
	case v == 0:
		return "— dBm"
	case estimated:
		return "~" + itoa(v) + " dBm"
	default:
		return itoa(v) + " dBm"
	}
}

// SignalText is the Wi-Fi signal in words, the same wherever it is shown:
// "-62 dBm (76%)".
func SignalText(percent, rssi int) string {
	t := signalText(BadgeLink{Signal: percent, RSSI: rssi})
	if percent >= 0 {
		t += " (" + itoa(percent) + "%)"
	}
	return t
}

func lossText(l BadgeLink) string {
	if l.Loss < 0 {
		return "— loss"
	}
	return itoa(l.Loss) + "% loss"
}

// The block has two columns: signal over router, and ping over loss. Each is as
// wide as its widest figures, so nothing moves while the readings change.
func signalColumn(l BadgeLink, s float64) float64 {
	f := face(true, linkFont*s)
	top := textWidth(f, "LAN")
	if l.WiFi {
		top = (barsWide+markGap)*s + math.Max(textWidth(f, widestSignal), textWidth(f, signalText(l))) + 2*s
	}
	low := (routerWide+markGap)*s + textWidth(face(true, routerFont*s), l.Router)
	return math.Max(top, low)
}

func pingColumn(l BadgeLink, s float64) float64 {
	big, small := face(true, linkFont*s), face(true, routerFont*s)
	w := math.Max(textWidth(big, widestPing), textWidth(small, widestLoss)) + 2*s // digits differ a little in width
	if len(l.Ping) > len(widestPing) {
		w = math.Max(w, textWidth(big, l.Ping))
	}
	return w
}

// linkWidth is the width of the link block at scale s.
func linkWidth(l BadgeLink, s float64) float64 {
	return signalColumn(l, s) + linkGap*s + pingColumn(l, s) + linkPad*s
}

// drawLink draws the block with its left edge at x.
func drawLink(img *image.RGBA, l BadgeLink, x, s float64) {
	x += linkPad / 2 * s
	f, small := face(true, linkFont*s), face(true, routerFont*s)
	top, low := 11*s, 29*s
	if l.WiFi {
		lit := signalLevel(l.Signal)
		colour := badgeGood
		switch {
		case l.Signal < 30:
			colour = badgeBad
		case l.Signal < 50:
			colour = badgeWarn
		}
		for i := 0; i < 4; i++ {
			c := badgeDim
			if i < lit {
				c = colour
			}
			bx := x + float64(i)*4*s
			fillRoundRect(img, bx, top+5*s-float64(i+1)*2.6*s, bx+3*s, top+5*s, 0.8*s, c)
		}
		drawText(img, f, x+(barsWide+markGap)*s, top, signalText(l), Cream)
	} else {
		drawText(img, f, x, top, "LAN", Cream)
	}

	right := x + signalColumn(l, s) + linkGap*s
	ping := Cream
	switch {
	case l.Ping == "—":
		ping = badgeBad
	case l.Slow:
		ping = badgeWarn
	}
	drawText(img, f, right, top, l.Ping, ping)
	loss := Cream
	switch {
	case l.Loss < 0:
	case l.Loss >= l.HighLoss && l.Loss > 0:
		loss = badgeBad
	case l.Loss > 0:
		loss = badgeWarn
	}
	drawText(img, small, right, low, lossText(l), loss)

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
