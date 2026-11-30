//go:build windows

package main

import (
	"strconv"
	"time"

	"network-monitor/internal/netmon"
	"network-monitor/internal/ui"
)

const (
	appsRecent = 15 * time.Minute
	appsStay   = 30 * time.Second // the card also closes with a click
)

// showApps reads which apps used the internet and shows them in a card. It runs only
// when asked: nothing is read in the background.
func (a *app) showApps() {
	if !a.appsBusy.CompareAndSwap(false, true) {
		return
	}
	defer a.appsBusy.Store(false)
	show := func(d ui.AppsData, stay time.Duration) {
		a.overlay.ShowPopup(ui.RenderApps(d, a.overlay.scale), stay)
	}
	show(ui.AppsData{Message: "Reading from Windows…"}, appsStay)

	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	got, err := readAppUsage(now, []time.Time{now.Add(-appsRecent), midnight})
	if err != nil {
		show(ui.AppsData{Message: "Could not read the figures: " + err.Error()}, appsStay)
		return
	}
	show(appsCard(netmon.RankApps(got[0], got[1]), now), appsStay)
}

// appsCard turns the ranked apps into the card's text.
func appsCard(rows []netmon.AppRow, now time.Time) ui.AppsData {
	amount := func(n uint64) string {
		if n == 0 {
			return "—"
		}
		return netmon.Bytes(n)
	}
	var d ui.AppsData
	var today uint64
	for i, r := range rows {
		today += r.Today.Down + r.Today.Up
		if i < ui.AppsShown {
			d.Rows = append(d.Rows, ui.AppsRow{Name: r.Name, Down: amount(r.Recent.Down), Up: amount(r.Recent.Up), Today: amount(r.Today.Down + r.Today.Up)})
		}
	}
	if len(rows) == 0 {
		d.Message = "Windows has no usage recorded yet."
		return d
	}
	d.Footer = "All " + strconv.Itoa(len(rows)) + " apps today: " + netmon.Bytes(today) + " · read " + now.Format("15:04") + " · from Windows"
	return d
}
