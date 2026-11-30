//go:build windows

package main

import (
	"os"
	"testing"
	"time"

	"network-monitor/internal/netmon"
)

// Set APPS_LIVE=1 to read this PC's real figures.
func TestReadAppUsageLive(t *testing.T) {
	if os.Getenv("APPS_LIVE") == "" {
		t.Skip("set APPS_LIVE=1 to read this PC's figures")
	}
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for i := 0; i < 3; i++ { // repeated, to catch memory mistakes
		start := time.Now()
		got, err := readAppUsage(time.Now(), []time.Time{now.Add(-15 * time.Minute), midnight})
		if err != nil {
			t.Fatal(err)
		}
		rows := netmon.RankApps(got[0], got[1])
		var all uint64
		for _, r := range rows {
			all += r.Today.Down + r.Today.Up
		}
		t.Logf("read in %s: %d apps, today %s", time.Since(start).Round(time.Millisecond), len(rows), netmon.Bytes(all))
		for _, r := range rows[:min(len(rows), 8)] {
			t.Logf("  %-20s 15 min: down %-8s up %-8s today %s", r.Name, netmon.Bytes(r.Recent.Down), netmon.Bytes(r.Recent.Up), netmon.Bytes(r.Today.Down+r.Today.Up))
		}
	}
}
