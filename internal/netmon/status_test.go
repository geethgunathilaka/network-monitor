package netmon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStatusSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "status.json")
	for i, state := range []string{"Online", "Offline"} { // the second replaces the first
		s := Status{At: time.Date(2026, 11, 30, 17, 0, i, 0, time.UTC), State: state, Signal: 62, RSSI: -73, PingMs: 13}
		if err := s.Save(p); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var got Status
		if json.Unmarshal(b, &got) != nil || got != s {
			t.Fatalf("read back %+v, want %+v", got, s)
		}
	}
}
