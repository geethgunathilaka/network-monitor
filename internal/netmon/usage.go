package netmon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Counter is the running byte count of one network adapter.
type Counter struct {
	ID     uint64
	Rx, Tx uint64
}

// Total is data transferred, in bytes.
type Total struct {
	Rx uint64 `json:"rx"`
	Tx uint64 `json:"tx"`
}

// Sum is download plus upload.
func (t Total) Sum() uint64 { return t.Rx + t.Tx }

func (t *Total) add(o Total) { t.Rx += o.Rx; t.Tx += o.Tx }

// Usage keeps data usage per day. It is saved between runs.
type Usage struct {
	Days   map[string]Total   `json:"days"` // "2006-01-02" in local time
	Last   map[string]Counter `json:"last"` // previous counters by adapter id
	LastAt time.Time          `json:"lastAt"`
}

const (
	dayKey   = "2006-01-02"
	keepDays = 400
	// staleGap: counters older than this from another day cannot be attributed to a day.
	staleGap = 10 * time.Minute
)

// Add takes the current adapter counters and returns the bytes moved since the last call.
func (u *Usage) Add(now time.Time, counters []Counter) Total {
	if u.Days == nil {
		u.Days = map[string]Total{}
	}
	if u.Last == nil {
		u.Last = map[string]Counter{}
	}
	today := now.Format(dayKey)
	stale := now.Sub(u.LastAt) > staleGap && u.LastAt.Format(dayKey) != today
	var delta Total
	for _, c := range counters {
		k := strconv.FormatUint(c.ID, 10)
		p, seen := u.Last[k]
		u.Last[k] = c
		if !seen || stale {
			continue // first sight: only remember where the count stands
		}
		if c.Rx >= p.Rx && c.Tx >= p.Tx {
			delta.add(Total{c.Rx - p.Rx, c.Tx - p.Tx})
		} else {
			delta.add(Total{c.Rx, c.Tx}) // the counter restarted (reboot or adapter reset)
		}
	}
	u.LastAt = now
	if delta.Sum() > 0 {
		d := u.Days[today]
		d.add(delta)
		u.Days[today] = d
		u.prune(now)
	}
	return delta
}

func (u *Usage) prune(now time.Time) {
	if len(u.Days) <= keepDays {
		return
	}
	oldest := now.AddDate(0, 0, -keepDays).Format(dayKey)
	for k := range u.Days {
		if k < oldest {
			delete(u.Days, k)
		}
	}
}

// Today is the data used today.
func (u *Usage) Today(now time.Time) Total { return u.Days[now.Format(dayKey)] }

// LastDays is the data used in the last n days, today included.
func (u *Usage) LastDays(now time.Time, n int) Total {
	var t Total
	for i := 0; i < n; i++ {
		t.add(u.Days[now.AddDate(0, 0, -i).Format(dayKey)])
	}
	return t
}

// Month is the data used in the current calendar month.
func (u *Usage) Month(now time.Time) Total { return u.LastDays(now, now.Day()) }

// LoadUsage reads saved usage; a missing or broken file starts empty.
func LoadUsage(path string) *Usage {
	u := &Usage{}
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, u) != nil {
			u = &Usage{}
		}
	}
	return u
}

// Save writes the usage file, replacing it in one step so a crash cannot truncate it.
func (u *Usage) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
