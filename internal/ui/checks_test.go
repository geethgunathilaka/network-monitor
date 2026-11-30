package ui

import (
	"image"
	"testing"
)

func TestChecksKeepTheirHeight(t *testing.T) {
	row := CheckRow{Time: "11:15", Down: "↓ 36.8 Mbps", Up: "↑ 35.8 Mbps"}
	card := func(c ChecksData) (*image.RGBA, ChecksData) {
		img := RenderCard(NetData{Checks: &c, Button: "Check line"}, 1.25)
		return img, c
	}
	none, a := card(ChecksData{})
	many, b := card(ChecksData{Rows: []CheckRow{row, row, row, row, row}, Older: true})
	if none.Bounds() != many.Bounds() {
		t.Fatalf("height must not depend on the history: %v %v", none.Bounds(), many.Bounds())
	}
	if !a.Area.Empty() {
		t.Fatalf("nothing to scroll: %v", a.Area)
	}
	button := CompactButton(many.Bounds(), 1.25)
	if b.Area.Empty() || !b.Area.In(many.Bounds()) || b.Area.Overlaps(button) {
		t.Fatalf("scroll area %v, button %v, card %v", b.Area, button, many.Bounds())
	}
	mid := (b.Area.Min.Y + b.Area.Max.Y) / 2
	for p, want := range map[image.Point]int{
		{b.Area.Max.X - 3, b.Area.Min.Y + 2}: -1,
		{b.Area.Max.X - 3, mid + 2}:          1,
		{b.Area.Min.X + 3, mid}:              0,
		{b.Area.Max.X - 3, b.Area.Max.Y + 5}: 0,
	} {
		if got := ScrollArrow(b.Area, 1.25, p); got != want {
			t.Errorf("arrow at %v = %d, want %d", p, got, want)
		}
	}
}
