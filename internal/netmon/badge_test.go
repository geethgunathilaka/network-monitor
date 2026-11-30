package netmon

import (
	"testing"
	"time"
)

func TestGate(t *testing.T) {
	g := Gate{Min: 50e3, Hold: 3 * time.Second}
	t0 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at       int // seconds
		down, up float64
		want     bool
	}{
		{0, 10e3, 10e3, false},  // quiet from the start
		{1, 49e3, 49e3, false},  // just under in both directions
		{2, 50e3, 0, true},      // download reaches the limit
		{3, 0, 0, true},         // stays briefly
		{4, 0, 0, true},         //
		{5, 0, 0, false},        // then leaves
		{6, 1e3, 200e3, true},   // upload alone is enough
		{20, 20e3, 20e3, false}, // long quiet
	} {
		if got := g.Show(t0.Add(time.Duration(c.at)*time.Second), c.down, c.up); got != c.want {
			t.Errorf("second %d: shown %v, want %v", c.at, got, c.want)
		}
	}
}

func TestTinyRate(t *testing.T) {
	for bps, want := range map[float64]string{0: "0k", 80e3: "80k", 999e3: "999k", 999.7e3: "1.0M", 1.24e6: "1.2M", 9.97e6: "10M", 48e6: "48M", 1.2e9: "1.2G"} {
		if got := TinyRate(bps); got != want {
			t.Errorf("TinyRate(%v) = %q, want %q", bps, got, want)
		}
	}
}
