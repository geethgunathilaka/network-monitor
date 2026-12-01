//go:build windows

package main

// The network monitor: every second it reads the traffic counters, every 2 seconds it
// pings, every 3 seconds it reads the adapter and Wi-Fi signal. It feeds the desktop
// meter, the tray menu, the pop-up warnings and the network log.

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"fyne.io/systray"

	"network-monitor/internal/alerts"
	"network-monitor/internal/config"
	"network-monitor/internal/netmon"
	"network-monitor/internal/trayicon"
	"network-monitor/internal/ui"
)

const (
	sleepGap    = 15 * time.Second // a longer pause between ticks means the PC slept
	startGrace  = 20 * time.Second // time for Wi-Fi to connect after start-up or sleep
	speedLimit  = 40 * time.Second
	badgeHold   = 3 * time.Second  // how long the badge stays after the speed drops
	speedSettle = 5 * time.Second  // pings this soon after a speed test do not count either
	checkSettle = 30 * time.Second // time online before a scheduled check
	scrollBack  = 30 * time.Second // the history returns to the newest after this long
	lookupEvery = 30 * time.Minute // how often the provider and public IP are checked
	lookupRetry = 2 * time.Minute
	routerFails = 3 // missed router pings in a row before it shows as down
)

type netMenu struct {
	state, ping, rate, data      *systray.MenuItem
	internet, local, line        *systray.MenuItem
	alerts, path, copy           *systray.MenuItem
	badge, badgeHome, badgeQuiet *systray.MenuItem
	badgeProvider, badgeLink     *systray.MenuItem
	speed, history, log, test    *systray.MenuItem
	auto                         *systray.MenuItem         // scheduled line checks on or off
	apps, icon                   *systray.MenuItem         // the apps card, and the live speed icon on or off
	every                        map[int]*systray.MenuItem // automatic speed test, by minutes
}

var speedChoices = []struct {
	minutes int
	title   string
}{{0, "Off (only when you ask)"}, {15, "Every 15 minutes"}, {30, "Every 30 minutes"}, {60, "Every hour"}, {180, "Every 3 hours"}}

func addNetMenu(cfg config.Config) netMenu {
	var m netMenu
	disabled("Network on this PC")
	m.state = disabled("Checking…")
	m.ping = disabled("")
	m.rate = disabled("")
	m.data = disabled("")
	m.internet = disabled("")
	m.local = disabled("")
	m.line = disabled("")
	m.alerts = systray.AddMenuItemCheckbox("Network alerts (down, back, slow, weak Wi-Fi)", "", cfg.NetAlerts)
	m.path = systray.AddMenuItemCheckbox("Show connection path on the meter", "Provider and public IP (looked up at ipinfo.io), router, this PC, line speed", cfg.NetShowPath)
	m.apps = systray.AddMenuItem("Show apps using the internet", "Data each app used in the last 15 minutes and today")
	m.icon = systray.AddMenuItemCheckbox("Live speed icon in the tray", "Download (green) and upload (orange) in Mbps; click it for the apps", cfg.NetSpeedIcon)
	m.badge = systray.AddMenuItemCheckbox("Speeds on the taskbar", "Download and upload beside the weather icon. Drag them to move; click for the apps", cfg.NetBadge)
	m.badgeQuiet = systray.AddMenuItemCheckbox(fmt.Sprintf("Hide them below %d kbps", cfg.NetBadgeMinKbps), "", cfg.NetBadgeHideQuiet)
	m.badgeProvider = systray.AddMenuItemCheckbox("Provider logo and public IP on the taskbar", "Shown when there is room before the Start button; the address is looked up at ipinfo.io", cfg.NetBadgeProvider)
	m.badgeLink = systray.AddMenuItemCheckbox("Wi-Fi signal, ping and router on the taskbar", "Beside the speeds", cfg.NetBadgeLink)
	m.badgeHome = systray.AddMenuItem("Put the speeds back in their place", "")
	m.copy = systray.AddMenuItem("Copy connection details", "Provider, addresses, ping and line speed, to paste into a message")
	m.speed = systray.AddMenuItem("Run speed test (uses data)", "Measures the bandwidth available now; uses about 70 MB on a 38 Mbps line, more on a faster one")
	m.auto = systray.AddMenuItemCheckbox("Automatic line checks", "Scheduled speed tests on or off; also the Auto switch on the meter", cfg.NetSpeedTestMinutes > 0)
	auto := systray.AddMenuItem("Test line speed automatically", "Each test uses data and fills the line for a few seconds")
	m.every = map[int]*systray.MenuItem{}
	for _, c := range speedChoices {
		m.every[c.minutes] = auto.AddSubMenuItemCheckbox(c.title, "", cfg.NetSpeedTestMinutes == c.minutes)
	}
	m.history = systray.AddMenuItem("Open line check history", "Speeds and outages with their times")
	m.log = systray.AddMenuItem("Open network log", "When the connection went down, came back or was slow")
	m.test = systray.AddMenuItem("Show a test network alert", "")
	return m
}

type netMonitor struct {
	app  *app
	menu netMenu

	mon    *netmon.Monitor
	usage  *netmon.Usage
	limits alerts.State
	probes prober
	wlan   wlanClient

	adapter  *adapter
	wifi     *wifiInfo
	down, up float64 // bits per second

	testing   bool
	auto      bool // the running test was started by the timer
	triedAt   time.Time
	testedAt  time.Time // when the latest speed test ended
	onlineAt  time.Time // since when the connection has been up
	speedNote string    // "running" or "failed", shown instead of the last result
	history   *netmon.History

	probed     netmon.Probe // the latest probe
	gate       netmon.Gate  // whether the taskbar badge is showing
	routerMiss int
	route      string // changes when the adapter, router or own address changes
	internet   netmon.Internet
	lookingUp  bool
	nextLookup time.Time

	statusAt   time.Time // when the lock screen widget's figures were last saved
	speed      chan struct{}
	copyAsk    chan struct{}
	quick      chan struct{} // the meter button
	scroll     chan int      // steps through the line checks
	offset     int           // how many of the newest checks are scrolled past
	scrolledAt time.Time
	quit, done chan struct{}
}

func dataPath(name string) string { return filepath.Join(filepath.Dir(config.Path()), name) }

func startNetwork(a *app, m netMenu) *netMonitor {
	n := &netMonitor{app: a, menu: m, mon: netmon.New(netmon.DefaultThresholds()),
		usage: netmon.LoadUsage(dataPath("network-usage.json")), limits: alerts.Load(dataPath("network-alerts-state.json")),
		history: netmon.LoadHistory(dataPath("network-checks.json")),
		speed:   make(chan struct{}, 1), copyAsk: make(chan struct{}, 1), quick: make(chan struct{}, 1), scroll: make(chan int, 16), quit: make(chan struct{}), done: make(chan struct{})}
	go n.run()
	return n
}

// stop saves the data usage and ends the monitor.
func (n *netMonitor) stop() {
	close(n.quit)
	select {
	case <-n.done:
	case <-time.After(2 * time.Second):
	}
}

type speedDone struct {
	r   netmon.SpeedResult
	err error
}

type lookupDone struct {
	route string
	v     netmon.Internet
	err   error
}

func (n *netMonitor) run() {
	defer close(n.done)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	probes := make(chan netmon.Probe, 1)
	speeds := make(chan speedDone, 1)
	lookups := make(chan lookupDone, 1)
	probing, was := false, false
	var last time.Time
	var graceUntil time.Time
	count := 0
	for {
		select {
		case <-n.quit:
			_ = n.usage.Save(dataPath("network-usage.json"))
			return

		case p := <-probes:
			probing = false
			cfg := n.app.config()
			if !p.OK && time.Now().Before(graceUntil) {
				continue
			}
			p.Busy = n.testing || time.Since(n.testedAt) < speedSettle
			n.probed = p
			if p.GatewayOK {
				n.routerMiss = 0
			} else {
				n.routerMiss++
			}
			n.report(cfg, n.mon.Add(time.Now(), p), p)
			n.publish(cfg)

		case <-n.speed:
			if n.testing {
				continue
			}
			n.startSpeed(speeds, false, false)
			n.publish(n.app.config())

		case <-n.quick:
			if n.testing {
				continue
			}
			n.startSpeed(speeds, true, false)
			n.publish(n.app.config())

		case step := <-n.scroll:
			last := max(len(n.history.Checks)-ui.ChecksShown, 0)
			n.offset, n.scrolledAt = min(max(n.offset+step, 0), last), time.Now()
			n.publish(n.app.config())

		case <-n.copyAsk:
			copyText(n.details(time.Now()))

		case l := <-lookups:
			n.lookingUp = false
			if l.route != n.route {
				continue // the network changed while asking
			}
			if l.err != nil {
				n.nextLookup = time.Now().Add(lookupRetry)
				continue
			}
			if old := n.internet; old.IP != "" && old.IP != l.v.IP {
				appendLog(time.Now(), "public IP changed", fmt.Sprintf("%s (%s) is now %s (%s)", old.IP, old.ISP, l.v.IP, l.v.ISP), "")
			}
			n.internet, n.nextLookup = l.v, time.Now().Add(lookupEvery)
			n.publish(n.app.config())

		case s := <-speeds:
			n.testing, n.testedAt = false, time.Now()
			n.speedFinished(s)
			n.publish(n.app.config())

		case <-tick.C:
			cfg := n.app.config()
			now := time.Now()
			gap := now.Round(0).Sub(last.Round(0)) // wall clock: includes time asleep
			fresh := !was || gap > sleepGap
			if fresh {
				n.mon.Resume()
				graceUntil = now.Add(startGrace)
				n.down, n.up, count = 0, 0, 0
			}
			was, last = true, now
			n.mon.T.SlowRTT = time.Duration(cfg.NetSlowPingMs) * time.Millisecond
			n.mon.T.SlowLoss = cfg.NetSlowLossPercent
			n.mon.T.WeakSignal = cfg.NetWeakSignalPercent

			if n.offset > 0 && now.Sub(n.scrolledAt) >= scrollBack {
				n.offset = 0
			}
			moved := n.usage.Add(now, readCounters())
			if !fresh && gap > 0 {
				// light smoothing so the figures can be read
				n.down = 0.4*n.down + 0.6*float64(moved.Rx)*8/gap.Seconds()
				n.up = 0.4*n.up + 0.6*float64(moved.Tx)*8/gap.Seconds()
			}
			if count%3 == 0 {
				n.adapter = activeAdapter()
				n.wifi = n.wlan.read()
				if n.wifi != nil && !n.wifi.Denied {
					n.report(cfg, n.mon.AddSignal(now, n.wifi.Signal), netmon.Probe{})
				}
			}
			if a := n.adapter; a != nil {
				if route := fmt.Sprint(a.Name, a.Gateway, a.IP); route != n.route {
					n.route, n.internet, n.nextLookup, n.routerMiss = route, netmon.Internet{}, time.Time{}, 0
				}
			}
			online := n.mon.State() == netmon.Online
			if !online {
				n.onlineAt = time.Time{}
			} else if n.onlineAt.IsZero() {
				n.onlineAt = now
				if now.Before(n.nextLookup) && n.internet.IP == "" {
					n.nextLookup = now
				}
			}
			if online && (cfg.NetShowPath || cfg.NetBadgeProvider) && !n.lookingUp && !now.Before(n.nextLookup) {
				n.lookingUp = true
				route := n.route
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					v, err := netmon.LookupInternet(ctx, &http.Client{}, netmon.LookupURL)
					lookups <- lookupDone{route, v, err}
				}()
			}
			// one scheduled check per period; wait briefly for the provider's name first
			if every := cfg.NetSpeedTestMinutes; every > 0 && online && !n.testing &&
				now.Sub(n.onlineAt) >= checkSettle && !n.lookingUp {
				if start, _ := netmon.Slot(now, every); n.triedAt.Before(start) && !n.checkedSince(start) {
					n.startSpeed(speeds, true, true)
				}
			}
			if count%2 == 0 && !probing {
				probing = true
				targets, a := append([]string(nil), cfg.NetPingTargets...), n.adapter
				go func() { probes <- n.probes.probe(targets, a) }()
			}
			if count%30 == 29 {
				_ = n.usage.Save(dataPath("network-usage.json"))
				n.checkDataLimit(cfg, now)
			}
			count++
			n.publish(cfg)
		}
	}
}

// popup shows a network warning card.
func (n *netMonitor) popup(cfg config.Config, title, body string, level ui.Level, atLeast time.Duration) {
	img := ui.RenderPopup(ui.PopupData{Title: title, Body: body, Level: level, NoBar: true}, n.app.overlay.scale)
	n.app.overlay.ShowPopup(img, max(atLeast, time.Duration(cfg.AlertSeconds)*time.Second))
	if cfg.AlertSound && level != ui.Good {
		beep()
	}
}

// report logs the events and shows their pop-ups.
func (n *netMonitor) report(cfg config.Config, events []netmon.Event, p netmon.Probe) {
	for _, e := range events {
		var title, body, what, span string
		level, stay := ui.Warn, time.Duration(0)
		switch e.Kind {
		case netmon.Down:
			what, title, level, stay = "down", "Internet is down", ui.Alert, 30*time.Second
			body = fmt.Sprintf("%s Since %s.", e.Reason, e.Since.Format("15:04:05"))
		case netmon.Up:
			what, title, level = "back", "Internet is back", ui.Good
			n.nextLookup = time.Time{} // the public address often changes after an outage
			span = netmon.Span(e.Duration)
			body = fmt.Sprintf("It was down for %s (%s to %s).", span, e.Since.Format("15:04"), e.At.Format("15:04"))
		case netmon.Slow:
			what, title = "slow", "Connection is slow"
			body = fmt.Sprintf("Ping averages %s with %.0f%% packet loss over the last minute.", netmon.Millis(e.Stats.Avg), e.Stats.Loss)
		case netmon.SlowCleared:
			what = "normal again"
			body = fmt.Sprintf("Ping averages %s with %.0f%% packet loss.", netmon.Millis(e.Stats.Avg), e.Stats.Loss)
		case netmon.WeakSignal:
			what, title = "weak Wi-Fi", "Weak Wi-Fi signal"
			name := "this network"
			if n.wifi != nil && n.wifi.SSID != "" {
				name = n.wifi.SSID
			}
			body = fmt.Sprintf("Signal is %d%% on %s. Move closer to the access point.", e.Signal, name)
		}
		switch e.Kind {
		case netmon.Down:
			n.record(netmon.Check{At: e.Since, Kind: netmon.CheckOutage, ISP: n.internet.ISP})
		case netmon.Up:
			n.history.EndOutage(e.Duration)
			_ = n.history.Save(dataPath("network-checks.json"))
			n.appendCheck(netmon.Check{At: e.Since, Kind: netmon.CheckOutage, Dur: e.Duration, ISP: n.internet.ISP})
		}
		appendLog(e.At, what, body, span)
		if title != "" && cfg.NetAlerts {
			n.popup(cfg, title, body, level, stay)
		}
	}
}

// appendCSV adds a row to a CSV file that opens in Excel, writing the header first when
// the file is new. A nil row writes only the header.
func appendCSV(name string, header, row []string) {
	path := dataPath(name)
	_, statErr := os.Stat(path)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.UseCRLF = true
	if os.IsNotExist(statErr) {
		_ = w.Write(header)
	}
	if row != nil {
		_ = w.Write(row)
	}
	w.Flush()
}

// appendLog adds a line to the network log.
func appendLog(at time.Time, event, detail, duration string) {
	appendCSV("network-log.csv", []string{"Time", "Event", "Details", "Down for"}, []string{at.Format("2006-01-02 15:04:05"), event, detail, duration})
}

func openLog() {
	path := dataPath("network-log.csv")
	if _, err := os.Stat(path); err != nil {
		appendLog(time.Now(), "log started", "No connection problems recorded yet.", "")
	}
	openText(path)
}

// checkDataLimit warns as this month's data passes each alert step of the limit.
func (n *netMonitor) checkDataLimit(cfg config.Config, now time.Time) {
	if cfg.NetDataLimitGB <= 0 {
		return
	}
	used := n.usage.Month(now).Sum()
	reset := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location())
	l := alerts.Limit{Name: "Data this month", Percent: float64(used) / (cfg.NetDataLimitGB * (1 << 30)) * 100, ResetsAt: reset}
	fired := n.limits.Check([]alerts.Limit{l}, cfg.AlertSteps)
	_ = n.limits.Save(dataPath("network-alerts-state.json"))
	if len(fired) == 0 || !cfg.NetAlerts {
		return
	}
	title := fmt.Sprintf("Data this month passed %.0f%%", fired[0].Step)
	body := fmt.Sprintf("%s used of your %g GB limit.", netmon.Bytes(used), cfg.NetDataLimitGB)
	img := ui.RenderPopup(ui.PopupData{Title: title, Body: body, Percent: l.Percent, Level: uiLevel(l.Percent)}, n.app.overlay.scale)
	n.app.overlay.ShowPopup(img, time.Duration(cfg.AlertSeconds)*time.Second)
	if cfg.AlertSound {
		beep()
	}
}

// switchLabel is the text of the automatic-checks switch.
func switchLabel(minutes int) string {
	switch {
	case minutes <= 0:
		return "Auto: Off"
	case minutes%60 == 0:
		return fmt.Sprintf("Auto: %dh", minutes/60)
	}
	return fmt.Sprintf("Auto: %dm", minutes)
}

// checkNow asks for a quick line check, from the button on the meter.
func (n *netMonitor) checkNow() {
	select {
	case n.quick <- struct{}{}:
	default:
	}
}

// scrollChecks moves through the line checks shown on the meter.
func (n *netMonitor) scrollChecks(step int) {
	select {
	case n.scroll <- step:
	default:
	}
}

// startSpeed begins a speed test: light uses less data, quiet shows no pop-up.
func (n *netMonitor) startSpeed(done chan<- speedDone, light, quiet bool) {
	n.testing, n.auto, n.triedAt, n.speedNote = true, quiet, time.Now(), "running"
	test := netmon.DefaultSpeedTest()
	if light {
		test = netmon.LightSpeedTest()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), speedLimit)
		defer cancel()
		r, err := test.Run(ctx)
		done <- speedDone{r, err}
	}()
}

// checkedSince reports whether the line was already measured at or after t.
func (n *netMonitor) checkedSince(t time.Time) bool {
	for _, c := range n.history.Recent(20) {
		if c.Kind != netmon.CheckOutage && !c.At.Before(t) {
			return true
		}
	}
	return false
}

// record adds a check to the history, saves it and writes finished ones to the CSV file.
func (n *netMonitor) record(c netmon.Check) {
	n.history.Add(c)
	n.offset = 0 // a new entry is shown at once
	_ = n.history.Save(dataPath("network-checks.json"))
	if c.Kind != netmon.CheckOutage { // an outage is written once it ends
		n.appendCheck(c)
	}
}

// appendCheck adds a line to the check history file, which opens in Excel.
func (n *netMonitor) appendCheck(c netmon.Check) {
	number := func(bps float64) string {
		if bps <= 0 {
			return ""
		}
		return fmt.Sprintf("%.1f", bps/1e6)
	}
	ping, lasted := "", ""
	if st := n.mon.Stats(); c.Kind != netmon.CheckOutage && st.Avg > 0 {
		ping = fmt.Sprintf("%d", st.Avg.Milliseconds())
	}
	if c.Dur > 0 {
		lasted = netmon.Span(c.Dur)
	}
	appendCSV(checksFile, checksHeader, []string{c.At.Format("2006-01-02 15:04:05"), c.Kind, number(c.Down), number(c.Up), ping, lasted, c.ISP, n.internet.IP})
}

const checksFile = "line-checks.csv"

var checksHeader = []string{"Time", "Result", "Download Mbps", "Upload Mbps", "Ping ms", "Down for", "Provider", "Public IP"}

func openHistory() {
	path := dataPath(checksFile)
	if _, err := os.Stat(path); err != nil {
		appendCSV(checksFile, checksHeader, nil)
	}
	openText(path)
}

// speedFinished records a result. Only a test the user asked for pops up.
func (n *netMonitor) speedFinished(s speedDone) {
	cfg := n.app.config()
	now := time.Now()
	n.speedNote = ""
	if s.r.Down <= 0 {
		why := "the test did not finish"
		if s.err != nil {
			why = s.err.Error()
		}
		// an outage already has its own entry
		if n.mon.State() != netmon.Offline {
			n.record(netmon.Check{At: n.triedAt, Kind: netmon.CheckFailed, ISP: n.internet.ISP})
		}
		appendLog(now, "speed test failed", why, "")
		if !n.auto {
			n.popup(cfg, "Speed test failed", why, ui.Warn, 0)
		}
		return
	}
	// a download figure is kept even when the upload could not be measured
	n.record(netmon.Check{At: n.triedAt, Kind: netmon.CheckOK, Down: s.r.Down, Up: s.r.Up, ISP: n.internet.ISP})
	if n.auto {
		return
	}
	dv, du := netmon.Rate(s.r.Down)
	up := "upload not measured"
	if s.r.Up > 0 {
		uv, uu := netmon.Rate(s.r.Up)
		up = "upload " + uv + " " + uu
	}
	body := fmt.Sprintf("Download %s %s, %s. The test used %s of data.", dv, du, up, netmon.Bytes(s.r.Used))
	n.popup(cfg, "Speed test finished", body, ui.Good, 20*time.Second)
}

// speedText is a speed with an arrow, or a dash when it was not measured.
func speedText(arrow string, bps float64) string {
	if bps <= 0 {
		return arrow + " —"
	}
	v, u := netmon.Rate(bps)
	return arrow + " " + v + " " + u
}

// when is the time of day, or the date for an earlier day.
func when(t, now time.Time) string {
	if t.Format("2006-01-02") == now.Format("2006-01-02") {
		return t.Format("15:04")
	}
	return t.Format("2 Jan")
}

// lineSpeed is the latest measured speed of the internet line, as short text.
func (n *netMonitor) lineSpeed(now time.Time) string {
	if n.speedNote == "running" {
		return "Line: testing…"
	}
	c, ok := n.history.Latest(n.internet.ISP)
	if !ok {
		return "Line speed: not tested yet"
	}
	return fmt.Sprintf("Line %s  %s · %s", speedText("↓", c.Down), speedText("↑", c.Up), when(c.At, now))
}

// checks is the history section of the meter.
func (n *netMonitor) checks(cfg config.Config, now time.Time) ui.ChecksData {
	d := ui.ChecksData{Schedule: "on request only"}
	if every := cfg.NetSpeedTestMinutes; every > 0 {
		_, next := netmon.Slot(now, every)
		d.Schedule = fmt.Sprintf("every %d min · next %s", every, next.Format("15:04"))
	}
	if n.speedNote == "running" {
		d.Schedule = "checking now…"
	}
	recent := n.history.Recent(n.offset + ui.ChecksShown)
	d.Newer, d.Older = n.offset > 0, n.offset+ui.ChecksShown < len(n.history.Checks)
	for _, c := range recent[min(n.offset, len(recent)):] {
		r := ui.CheckRow{Time: when(c.At, now)}
		switch {
		case c.Kind == netmon.CheckOutage:
			r.Bad = true
			switch {
			case c.Dur > 0:
				r.Note = "DOWN for " + netmon.Span(c.Dur)
			case c.Dur == 0:
				r.Note = "DOWN now"
			default:
				r.Note = "DOWN (end not seen)"
			}
		case c.Kind == netmon.CheckFailed:
			r.Note, r.Bad = "Speed test failed", true
		default:
			r.Down, r.Up = speedText("↓", c.Down), speedText("↑", c.Up)
		}
		d.Rows = append(d.Rows, r)
	}
	tests, outages, down := n.history.Today(now)
	checked := "checks"
	if tests == 1 {
		checked = "check"
	}
	d.Summary = fmt.Sprintf("Today: %d %s, no outage seen", tests, checked)
	if outages > 0 {
		word := "outages"
		if outages == 1 {
			word = "outage"
		}
		d.Summary, d.Outage = fmt.Sprintf("Today: %d %s, %d %s, down %s", tests, checked, outages, word, netmon.Span(down)), true
	}
	if n.offset > 0 {
		d.Summary, d.Outage = fmt.Sprintf("Older: %d–%d of %d checks", n.offset+1, n.offset+len(d.Rows), len(n.history.Checks)), false
	}
	return d
}

func ipText(ip fmt.Stringer, ok bool) string {
	if !ok {
		return "—"
	}
	return ip.String()
}

// path is the route from the provider to this PC, for the meter and the menu.
func (n *netMonitor) path(now time.Time) ui.PathData {
	p := ui.PathData{ISP: "Internet", PublicIP: "—", Line: n.lineSpeed(now), RouterIP: "—", PCName: "This PC"}
	if name, err := os.Hostname(); err == nil {
		p.PCName = name
	}
	if n.internet.IP != "" {
		p.PublicIP = n.internet.IP
		if n.internet.ISP != "" {
			p.ISP = n.internet.ISP
		}
	}
	switch n.mon.State() {
	case netmon.Online:
		p.Internet = ui.LinkUp
	case netmon.Offline:
		p.Internet = ui.LinkDown
	}
	a := n.adapter
	if a == nil {
		p.Router = ui.LinkDown
		return p
	}
	p.WiFi = a.WiFi
	p.PCIP = ipText(a.IP, a.IP != nil)
	p.RouterIP = ipText(a.Gateway, a.Gateway != nil)
	switch {
	case n.probed.GatewayOK:
		p.Router, p.RouterPing = ui.LinkUp, netmon.Millis(n.probed.GatewayRTT)
	case n.mon.RouterSeen() && n.routerMiss >= routerFails:
		p.Router, p.RouterPing = ui.LinkDown, "no reply"
	case n.mon.RouterSeen():
		p.Router = ui.LinkUp // one missed ping is not a fault
	case n.mon.State() == netmon.Online:
		p.Router, p.RouterPing = ui.LinkUp, "ignores ping"
	}
	return p
}

// details is the connection summary for the clipboard.
func (n *netMonitor) details(now time.Time) string {
	cfg := n.app.config()
	p, d, st := n.path(now), n.view(cfg, now), n.mon.Stats()
	line := "not tested yet"
	if c, ok := n.history.Latest(n.internet.ISP); ok {
		line = fmt.Sprintf("%s, %s (tested %s)", speedText("download", c.Down), speedText("upload", c.Up), c.At.Format("2 Jan 15:04"))
	}
	lines := []string{
		"Connection details, " + now.Format("2 Jan 2006 15:04"),
		"Internet provider: " + p.ISP,
		"Public IP: " + p.PublicIP,
		"Status: " + d.Status,
		fmt.Sprintf("Ping: %s, average %s, jitter %s, packet loss %.0f%%", d.Ping, netmon.Millis(st.Avg), netmon.Millis(st.Jitter), st.Loss),
		"Line speed: " + line,
		"Router: " + p.RouterIP + " " + p.RouterPing,
		"This PC: " + p.PCName + ", " + p.PCIP,
		"Network: " + d.Name,
	}
	if d.WiFi && d.Signal >= 0 {
		lines = append(lines, "Wi-Fi signal: "+ui.SignalText(d.Signal, n.rssi()))
	}
	return strings.ReplaceAll(strings.Join(lines, "\r\n"), "—", "-")
}

// copyText puts text on the Windows clipboard.
func copyText(s string) {
	cmd := exec.Command("clip.exe")
	cmd.Stdin = strings.NewReader(s)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

// mbps formats a link speed given in bits per second.
func mbps(bps uint64) string { return fmt.Sprintf("%.0f", float64(bps)/1e6) }

func linkLabel(rx, tx uint64) string {
	if rx == 0 || rx == ^uint64(0) {
		return "—"
	}
	if rx == tx {
		return mbps(rx) + " Mbps"
	}
	return fmt.Sprintf("↓%s ↑%s Mbps", mbps(rx), mbps(tx))
}

// view turns the latest readings into what the meter shows.
func (n *netMonitor) view(cfg config.Config, now time.Time) ui.NetData {
	st := n.mon.Stats()
	d := ui.NetData{Status: "Checking…", StatusLevel: ui.OK, Name: "No network", Ping: "—", Signal: -1,
		Link: "—", Today: netmon.Bytes(n.usage.Today(now).Sum())}
	d.Down, d.DownUnit = netmon.Rate(n.down)
	d.Up, d.UpUnit = netmon.Rate(n.up)

	switch n.mon.State() {
	case netmon.Offline:
		d.Status, d.StatusLevel = "Offline "+netmon.Span(now.Sub(n.mon.DownSince())), ui.Alert
		d.PingSub, d.PingLevel = "no reply", ui.Alert
	case netmon.Online:
		d.Status, d.StatusLevel = "Online", ui.Good
		d.Ping = netmon.Millis(st.Last)
		d.PingSub = fmt.Sprintf("%.0f%% loss", st.Loss)
		if n.mon.IsSlow() {
			d.Status, d.StatusLevel, d.PingLevel = "Slow", ui.Warn, ui.Warn
		}
	}

	a, w := n.adapter, n.wifi
	switch {
	case w != nil && (a == nil || a.WiFi):
		d.WiFi, d.Name = true, w.SSID
		if w.Denied {
			d.Name, d.SignalSub = "Wi-Fi", "no access"
			break
		}
		d.Signal = w.Signal
		if w.RSSI < 0 {
			d.SignalSub = fmt.Sprintf("%d dBm", w.RSSI)
		}
		d.Link = linkLabel(uint64(w.RxKbps)*1000, uint64(w.TxKbps)*1000)
	case a != nil:
		d.Name, d.SignalSub, d.Link = a.Name, "Wired", linkLabel(a.Rx, a.Tx)
		if a.WiFi {
			d.SignalSub = "Wi-Fi"
		}
	default:
		d.SignalSub = "None"
	}
	if cfg.NetShowPath {
		p, c := n.path(now), n.checks(cfg, now)
		p.Line = "" // the check list shows the speeds
		d.Path, d.Checks = &p, &c
	}
	d.Button, d.Busy = "Check line", n.speedNote == "running"
	d.Switch, d.SwitchOn = switchLabel(cfg.NetSpeedTestMinutes), cfg.NetSpeedTestMinutes > 0
	if d.Busy {
		d.Button = "Checking…"
	}
	if _, ok := n.history.Latest(n.internet.ISP); ok || n.speedNote != "" {
		d.SpeedTest = n.lineSpeed(now)
	}
	return d
}

// publish refreshes the meter, the tray menu and the tooltip.
func (n *netMonitor) publish(cfg config.Config) {
	now := time.Now()
	d := n.view(cfg, now)
	st := n.mon.Stats()

	state := d.Status + " · " + d.Name + channelLabel(n.wifi, d.WiFi)
	if d.WiFi && d.Signal >= 0 {
		state += " · " + ui.SignalText(d.Signal, n.rssi())
	}
	setTitle(n.menu.state, state)
	ping := "Ping: waiting"
	if n.mon.State() == netmon.Online {
		ping = fmt.Sprintf("Ping %s (average %s, jitter %s, %.0f%% loss)", netmon.Millis(st.Last), netmon.Millis(st.Avg), netmon.Millis(st.Jitter), st.Loss)
	}
	setTitle(n.menu.ping, ping)
	setTitle(n.menu.rate, fmt.Sprintf("Now ↓ %s %s  ↑ %s %s · link %s", d.Down, d.DownUnit, d.Up, d.UpUnit, d.Link))
	setTitle(n.menu.data, fmt.Sprintf("Data: today %s · 7 days %s · this month %s", d.Today,
		netmon.Bytes(n.usage.LastDays(now, 7).Sum()), netmon.Bytes(n.usage.Month(now).Sum())))

	p := n.path(now)
	setTitle(n.menu.internet, "Internet: "+p.ISP+" · "+p.PublicIP)
	setTitle(n.menu.local, "Router "+p.RouterIP+" · "+p.PCName+" "+p.PCIP)
	setTitle(n.menu.line, p.Line)

	tip := fmt.Sprintf("%s · %s · ↓ %s %s", d.Status, d.Ping, d.Down, d.DownUnit)
	n.app.setNetwork(&d, tip, trayState(n.mon.State()))

	if now.Sub(n.statusAt) >= statusEvery {
		n.statusAt = now
		_ = n.status(now, d.Name != "No network" && !d.WiFi, d.Signal).Save(dataPath("status.json"))
	}

	n.gate.Min, n.gate.Hold = float64(cfg.NetBadgeMinKbps)*1000, badgeHold
	active := n.gate.Show(now, n.down, n.up)
	if cfg.NetBadge && (active || !cfg.NetBadgeHideQuiet) {
		b := ui.Badge{Down: netmon.TinyRate(n.down), Up: netmon.TinyRate(n.up), Offline: n.mon.State() == netmon.Offline}
		if cfg.NetBadgeProvider && n.internet.IP != "" {
			b.Provider, b.Address = n.internet.ISP, n.internet.IP
			if b.Provider == "" {
				b.Provider = "Internet"
			}
		}
		if cfg.NetBadgeLink {
			l := &ui.BadgeLink{WiFi: d.WiFi || (n.adapter != nil && n.adapter.WiFi), Signal: d.Signal,
				Ping: d.Ping, Slow: n.mon.IsSlow(), Loss: -1, HighLoss: int(cfg.NetSlowLossPercent),
				Router: p.RouterIP, RouterDown: p.Router == ui.LinkDown}
			if d.WiFi && n.wifi != nil {
				l.RSSI = n.wifi.RSSI
			}
			if state := n.mon.State(); state == netmon.Online || state == netmon.Offline {
				l.Loss = int(st.Loss + 0.5)
			}
			b.Link = l
		}
		n.app.overlay.ShowBadge(b, cfg.NetBadgeX, cfg.NetBadgeY)
	} else {
		n.app.overlay.HideBadge()
	}

	if !cfg.NetSpeedIcon {
		n.app.overlay.speed.remove()
		return
	}
	n.app.overlay.speed.set(n.app.overlay.scale, netmon.ShortRate(n.down), netmon.ShortRate(n.up), n.mon.State() == netmon.Offline,
		fmt.Sprintf("%s\nDownload %s %s\nUpload %s %s\nClick: apps using the internet", d.Status, d.Down, d.DownUnit, d.Up, d.UpUnit))
}

func channelLabel(w *wifiInfo, shown bool) string {
	if !shown || w == nil || w.Channel == 0 {
		return ""
	}
	return fmt.Sprintf(" (channel %d)", w.Channel)
}

// rssi is the Wi-Fi strength in dBm, 0 when unknown.
func (n *netMonitor) rssi() int {
	if n.wifi == nil {
		return 0
	}
	return n.wifi.RSSI
}

const statusEvery = 10 * time.Second

// status is what the lock screen widget shows.
func (n *netMonitor) status(now time.Time, wired bool, signal int) netmon.Status {
	st := n.mon.Stats()
	s := netmon.Status{At: now, State: "Checking", Provider: n.internet.ISP, Wired: wired, Signal: signal,
		RSSI: n.rssi(), PingMs: -1, Loss: -1, Today: n.usage.Today(now).Sum()}
	switch n.mon.State() {
	case netmon.Online:
		s.State, s.PingMs, s.Loss = "Online", int(st.Last.Milliseconds()), int(st.Loss+0.5)
		if n.mon.IsSlow() {
			s.State = "Slow"
		}
	case netmon.Offline:
		s.State, s.Loss = "Offline", int(st.Loss+0.5)
	}
	if c, ok := n.history.Latest(n.internet.ISP); ok {
		s.CheckDown, s.CheckUp = c.Down, c.Up
	}
	return s
}

// testAlert shows what a "down" warning looks like.
func (n *netMonitor) testAlert() {
	cfg := n.app.config()
	n.popup(cfg, "Test alert · Internet is down", "Router answers, so the internet line or provider is down. Since "+time.Now().Format("15:04:05")+".", ui.Alert, 0)
}

// trayState is the app icon's colour for a connection state.
func trayState(s netmon.State) trayicon.State {
	switch s {
	case netmon.Online:
		return trayicon.Online
	case netmon.Offline:
		return trayicon.Offline
	}
	return trayicon.Unknown
}
