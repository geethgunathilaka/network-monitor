package netmon

// When the taskbar badge shows, and the short figures on it.

import (
	"fmt"
	"time"
)

// Gate decides whether the badge is visible. It appears at once when the download or
// upload speed reaches Min, and leaves after both have stayed under it for Hold, so
// it does not flicker.
type Gate struct {
	Min  float64 // bits per second
	Hold time.Duration

	last time.Time // when a speed was last at or above Min
}

// Show takes the current speeds in bits per second.
func (g *Gate) Show(now time.Time, down, up float64) bool {
	if down >= g.Min || up >= g.Min {
		g.last = now
		return true
	}
	return !g.last.IsZero() && now.Sub(g.last) < g.Hold
}

// TinyRate is a speed in a few characters with its unit letter: "80k", "1.2M", "48M".
func TinyRate(bps float64) string {
	switch {
	case bps < 999.5e3:
		return fmt.Sprintf("%.0fk", bps/1e3)
	case bps < 9.95e6:
		return fmt.Sprintf("%.1fM", bps/1e6)
	case bps < 999.5e6:
		return fmt.Sprintf("%.0fM", bps/1e6)
	}
	return fmt.Sprintf("%.1fG", bps/1e9)
}
