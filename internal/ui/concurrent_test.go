package ui

import (
	"sync"
	"testing"
)

// The taskbar badge is drawn on the window thread while the meter is drawn
// elsewhere, with the same cached fonts. This panicked before drawing was locked.
func TestDrawingAtOnce(t *testing.T) {
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					t.Error("drawing crashed:", r)
				}
			}()
			link := BadgeLink{WiFi: true, Signal: 65, RSSI: -62, Ping: "12 ms", HighLoss: 10, Router: "192.168.10.1"}
			for i := 0; i < 300; i++ {
				b := Badge{Down: "4.6M", Up: "62k", Provider: "Some Provider", Address: "203.0.113.255", Link: &link}
				if RenderBadge(b, 1.25).Bounds().Dx() != BadgeSize(b, 1.25) {
					t.Error("the badge and its size disagree")
					return
				}
			}
		}()
	}
	wg.Wait()
}
