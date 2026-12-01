package netmon

import (
	"encoding/json"
	"os"
	"time"
)

// Status is what the monitor shows, saved for the lock screen widget. It holds no
// addresses and no network name: the lock screen can be read by anyone nearby.
type Status struct {
	At        time.Time `json:"at"`
	State     string    `json:"state"` // "Online", "Slow", "Offline" or "Checking"
	Provider  string    `json:"provider"`
	Wired     bool      `json:"wired"`
	Signal    int       `json:"signal"`    // Wi-Fi percent, -1 when unknown
	RSSI      int       `json:"rssi"`      // dBm, 0 when unknown
	PingMs    int       `json:"pingMs"`    // -1 without an answer
	Loss      int       `json:"loss"`      // percent, -1 when unknown
	Today     uint64    `json:"today"`     // bytes used today
	CheckDown float64   `json:"checkDown"` // latest line check, bits per second; 0 when none
	CheckUp   float64   `json:"checkUp"`
}

// Save writes the status to path in one step, so a reader never sees half of it.
func (s Status) Save(path string) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
