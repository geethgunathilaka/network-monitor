package netmon

// The history of line checks: scheduled and requested speed tests, and outages, so one
// can see later whether the line was down.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Check results.
const (
	CheckOK     = "ok"     // speed measured
	CheckFailed = "failed" // connected, but the speed test did not work
	CheckOutage = "outage" // the internet was down
)

// Check is one entry of the history.
type Check struct {
	At   time.Time `json:"at"` // for an outage, when it began
	Kind string    `json:"kind"`
	Down float64   `json:"down,omitempty"` // bits per second
	Up   float64   `json:"up,omitempty"`   // 0 when it could not be measured
	// Dur is how long an outage lasted: 0 while it goes on, negative when the end was
	// not seen because the meter was closed.
	Dur time.Duration `json:"dur,omitempty"`
	ISP string        `json:"isp,omitempty"`
}

// History holds the latest checks, oldest first.
type History struct {
	Checks []Check `json:"checks"`
}

const keepChecks = 1000

// Add appends a check.
func (h *History) Add(c Check) {
	h.Checks = append(h.Checks, c)
	if n := len(h.Checks) - keepChecks; n > 0 {
		h.Checks = h.Checks[n:]
	}
}

// EndOutage closes the open outage, if any.
func (h *History) EndOutage(lasted time.Duration) {
	for i := len(h.Checks) - 1; i >= 0; i-- {
		if c := &h.Checks[i]; c.Kind == CheckOutage && c.Dur == 0 {
			c.Dur = max(lasted, time.Second)
			return
		}
	}
}

// Recent returns up to n checks, newest first.
func (h *History) Recent(n int) []Check {
	var out []Check
	for i := len(h.Checks) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, h.Checks[i])
	}
	return out
}

// Latest is the newest measured speed on the given provider ("" matches any).
func (h *History) Latest(isp string) (Check, bool) {
	for i := len(h.Checks) - 1; i >= 0; i-- {
		c := h.Checks[i]
		if c.Kind == CheckOK && (isp == "" || c.ISP == "" || c.ISP == isp) {
			return c, true
		}
	}
	return Check{}, false
}

// Today counts today's speed tests and outages, and the total time down.
func (h *History) Today(now time.Time) (tests, outages int, down time.Duration) {
	day := now.Format(dayKey)
	for _, c := range h.Checks {
		if c.At.Format(dayKey) != day {
			continue
		}
		if c.Kind != CheckOutage {
			tests++
			continue
		}
		outages++
		switch {
		case c.Dur > 0:
			down += c.Dur
		case c.Dur == 0:
			down += now.Sub(c.At)
		}
	}
	return
}

// Slot returns the start of the current check period and of the next one. Periods are
// counted from midnight, so "every 15 minutes" falls on :00, :15, :30 and :45.
func Slot(now time.Time, minutes int) (start, next time.Time) {
	y, mo, d := now.Date()
	since := now.Hour()*60 + now.Minute()
	since -= since % minutes
	start = time.Date(y, mo, d, 0, since, 0, 0, now.Location())
	next = time.Date(y, mo, d, 0, since+minutes, 0, 0, now.Location())
	if tomorrow := time.Date(y, mo, d+1, 0, 0, 0, 0, now.Location()); next.After(tomorrow) {
		next = tomorrow
	}
	return
}

// LoadHistory reads the saved history; a missing or broken file starts empty. An outage
// still open belongs to an earlier run, so its end is unknown.
func LoadHistory(path string) *History {
	h := &History{}
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, h) != nil {
		h = &History{}
	}
	for i := range h.Checks {
		if c := &h.Checks[i]; c.Kind == CheckOutage && c.Dur == 0 {
			c.Dur = -1
		}
	}
	return h
}

// Save writes the history, replacing the file in one step.
func (h *History) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
