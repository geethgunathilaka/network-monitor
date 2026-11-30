package ui

// The line checks under the connection path: the latest two, with older ones reached by
// scrolling, so the meter keeps the same height however long the history is.

import (
	"image"
	"math"
)

// ChecksShown is how many checks are visible at once.
const ChecksShown = 2

const (
	checkRowH  = 15 // row height at scale 1
	arrowWidth = 20 // width of the scroll arrows column
)

// CheckRow is one line check: a time with either speeds or a note.
type CheckRow struct {
	Time     string
	Down, Up string // "↓ 37.8 Mbps"
	Note     string // used instead of the speeds, for outages and failures
	Bad      bool
}

// ChecksData is the history section.
type ChecksData struct {
	Schedule     string     // "every 15 min · next 11:30"
	Rows         []CheckRow // the visible ones, newest first
	Newer, Older bool       // there is more to scroll to in that direction
	Summary      string     // "Today: 12 checks, no outage"
	Outage       bool       // the summary reports trouble

	// Area is set while drawing: where the mouse can scroll, empty when there is
	// nothing to scroll.
	Area image.Rectangle
}

// ScrollArrow tells which arrow of the scroll area p is on: -1 newer, 1 older, 0 none.
func ScrollArrow(area image.Rectangle, s float64, p image.Point) int {
	if !p.In(area) || p.X < area.Max.X-int(math.Round(arrowWidth*s)) {
		return 0
	}
	if p.Y < (area.Min.Y+area.Max.Y)/2 {
		return -1
	}
	return 1
}

// checksHeight is the height of the section, divider included, at scale 1.
const checksHeight = 20 + ChecksShown*checkRowH + 18

// arrow draws a small triangle pointing up or down, centred at cx,cy.
func arrow(img *image.RGBA, cx, cy, s float64, up, enabled bool) {
	c := Cream
	if !enabled {
		c = DarkTrack
	}
	h, half := 6*s, 4.5*s
	for y := int(cy - h/2 - 1); y <= int(cy+h/2+1); y++ {
		t := (float64(y) + 0.5 - (cy - h/2)) / h // 0 at the top, 1 at the bottom
		if !up {
			t = 1 - t
		}
		if t < 0 || t > 1 {
			continue
		}
		for x := int(cx - half - 1); x <= int(cx+half+1); x++ {
			blend(img, x, y, c, clamp01(half*t+0.5-math.Abs(float64(x)+0.5-cx)))
		}
	}
}

func drawChecks(img *image.RGBA, x0, x1, y, s float64, c *ChecksData) {
	fHead := face(true, 10.5*s)
	fSmall := face(false, 9.5*s)
	fRow := face(false, 10*s)
	fNum := face(true, 10*s)

	drawText(img, fHead, x0, y+8*s, "Line checks", Cream)
	drawText(img, fSmall, x1-textWidth(fSmall, c.Schedule), y+8*s, c.Schedule, Muted)
	y += 18 * s
	top := y
	right := x1
	scrolls := c.Newer || c.Older
	if scrolls {
		right = x1 - arrowWidth*s
	}
	if len(c.Rows) == 0 {
		drawText(img, fRow, x0, y+7*s, "No check yet", Muted)
	}
	for i, r := range c.Rows {
		if i == ChecksShown {
			break
		}
		cy := y + float64(i)*checkRowH*s + 7.5*s
		drawText(img, fRow, x0, cy, r.Time, Muted)
		x := x0 + 40*s
		if r.Note != "" {
			col := Cream
			if r.Bad {
				col = Red
			}
			note := fit(func(t string) float64 { return textWidth(fNum, t) }, r.Note, right-x)
			drawText(img, fNum, x, cy, note, col)
		} else {
			drawText(img, fNum, x, cy, r.Down, Cream)
			drawText(img, fNum, right-textWidth(fNum, r.Up), cy, r.Up, Cream)
		}
	}
	y += ChecksShown * checkRowH * s
	c.Area = image.Rectangle{}
	if scrolls {
		c.Area = image.Rect(int(x0), int(top), int(math.Ceil(x1+4*s)), int(y))
		ax := x1 - arrowWidth*s/2 + 4*s
		arrow(img, ax, top+checkRowH*s/2, s, true, c.Newer)
		arrow(img, ax, top+checkRowH*s*1.5, s, false, c.Older)
	}
	col := Muted
	if c.Outage {
		col = Amber
	}
	drawText(img, fSmall, x0, y+9*s, fit(func(t string) float64 { return textWidth(fSmall, t) }, c.Summary, x1-x0), col)
}
