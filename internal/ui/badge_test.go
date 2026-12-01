package ui

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

func TestBadge(t *testing.T) {
	for name, want := range map[string]bool{"Sri Lanka Telecom Internet": true, "Dialog Axiata PLC.": true, "SLT-Mobitel": true, "Some Other ISP": false} {
		if got := providerLogo(name) != nil; got != want {
			t.Errorf("logo for %q: %v, want %v", name, got, want)
		}
	}
	plain := Badge{Down: "999k", Up: "180M"}
	full := Badge{Down: "4.6M", Up: "62k", Provider: "Sri Lanka Telecom Internet", Address: "203.0.113.255"}
	if BadgeSize(full, 1.25) <= BadgeSize(plain, 1.25) || RenderBadge(full, 1.25).Bounds().Dx() != BadgeSize(full, 1.25) {
		t.Fatal("the provider block must widen the badge")
	}
	if BadgeSize(plain, 1) != BadgeWidth || BadgeSize(Badge{Offline: true, Provider: "x"}, 1) != BadgeWidth {
		t.Fatal("without a provider, or offline, only the figures show")
	}
	if dir := os.Getenv("UI_PREVIEW_DIR"); dir != "" {
		dialog := full
		dialog.Provider, dialog.Address = "Dialog Axiata PLC.", "198.51.100.130"
		for n, img := range map[string]*image.RGBA{"badge-slt.png": RenderBadge(full, 1.25), "badge-dialog.png": RenderBadge(dialog, 1.25)} {
			f, err := os.Create(dir + "/" + n)
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, img)
			f.Close()
		}
	}
}

func TestSignalAndLoss(t *testing.T) {
	for want, l := range map[string]BadgeLink{
		"-62 dBm":  {Signal: 76, RSSI: -62},
		"~-70 dBm": {Signal: 60}, // no reading from the driver: estimated
		"— dBm":    {Signal: -1},
	} {
		if got := signalText(l); got != want {
			t.Errorf("signal %+v: %q, want %q", l, got, want)
		}
	}
	for percent, bars := range map[int]int{-1: 0, 0: 0, 1: 1, 29: 1, 30: 2, 49: 2, 50: 3, 74: 3, 75: 4, 100: 4} {
		if got := signalLevel(percent); got != bars {
			t.Errorf("%d%%: %d bars, want %d", percent, got, bars)
		}
	}
	if got := SignalText(53, -75); got != "-75 dBm (53%)" {
		t.Errorf("signal in the menu: %q", got)
	}
	if lossText(BadgeLink{Loss: -1}) != "— loss" || lossText(BadgeLink{Loss: 3}) != "3% loss" {
		t.Error("loss wording")
	}
}

func TestBadgeLink(t *testing.T) {
	base := Badge{Down: "4.6M", Up: "62k"}
	good := BadgeLink{WiFi: true, Signal: 65, RSSI: -62, Ping: "12 ms", HighLoss: 10, Router: "192.168.10.1"}
	with := base
	with.Link = &good
	for _, s := range []float64{1, 1.25, 2} {
		if BadgeSize(with, s) <= BadgeSize(base, s) || RenderBadge(with, s).Bounds().Dx() != BadgeSize(with, s) {
			t.Fatalf("scale %v: the link block must widen the badge", s)
		}
	}
	// the width holds still while the figures change
	other := good
	other.Ping, other.RSSI, other.Loss = "240 ms", -100, 100
	moved := base
	moved.Link = &other
	if BadgeSize(moved, 1.25) != BadgeSize(with, 1.25) {
		t.Fatal("the badge must not change width with the ping or signal")
	}
	offline := with
	offline.Offline = true
	if BadgeSize(offline, 1) <= BadgeWidth {
		t.Fatal("offline, the signal and router still show")
	}
	if dir := os.Getenv("UI_PREVIEW_DIR"); dir != "" {
		sheet := image.NewRGBA(image.Rect(0, 0, 400, 260))
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x1f, 0x22, 0x28, 0xff}), image.Point{}, draw.Src)
		weak := BadgeLink{WiFi: true, Signal: 22, RSSI: -84, Ping: "310 ms", Slow: true, Loss: 17, HighLoss: 10, Router: "192.168.10.1"}
		wired := BadgeLink{Signal: -1, Ping: "3 ms", HighLoss: 10, Router: "10.0.0.1"}
		lost := BadgeLink{WiFi: true, Signal: 48, RSSI: -73, Ping: "—", Loss: 100, HighLoss: 10, Router: "192.168.10.1", RouterDown: true}
		slt := Badge{Down: "4.6M", Up: "62k", Link: &good, Provider: "Sri Lanka Telecom Internet", Address: "203.0.113.255"}
		for i, b := range []Badge{slt, {Down: "80k", Up: "12k", Link: &weak}, {Down: "180M", Up: "999k", Link: &wired}, {Offline: true, Link: &lost}} {
			img := RenderBadge(b, 1.5)
			draw.Draw(sheet, img.Bounds().Add(image.Pt(10, 4+i*64)), img, image.Point{}, draw.Over)
		}
		f, err := os.Create(dir + "/badge-link.png")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, sheet)
	}
}
