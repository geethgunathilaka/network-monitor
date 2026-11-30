//go:build windows

// Network Monitor: a Windows tray app that watches this PC's connection (speed, ping,
// Wi-Fi signal, bandwidth, data used, which apps use it), keeps a history of line
// checks and warns when the internet is down.
package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/systray"

	"network-monitor/internal/config"
	"network-monitor/internal/trayicon"
	"network-monitor/internal/ui"
)

var version = "dev" // set at build time with -ldflags "-X main.version=..."

func main() {
	if !singleInstance() {
		return
	}
	logCrashes()
	enableDPIAwareness()
	systray.Run(onReady, func() {})
}

// logCrashes writes the report of a fatal error to crash.log beside the settings, so a
// monitor that stops unexpectedly leaves a reason behind.
func logCrashes() {
	_, _ = config.Load() // makes sure the folder exists
	f, err := os.OpenFile(filepath.Join(filepath.Dir(config.Path()), "crash.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close() // the runtime keeps its own handle
	fmt.Fprintf(f, "--- %s started %s\n", version, time.Now().Format("2006-01-02 15:04:05"))
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}

type menu struct {
	widget, onTop             *systray.MenuItem
	styles, positions         map[string]*systray.MenuItem
	settings, autostart, quit *systray.MenuItem
	net                       netMenu
}

var (
	styleNames = []struct{ key, title string }{{"compact", "Compact card"}, {"bar", "Full bar"}}
	posNames   = []struct{ key, title string }{
		{"top-left", "Top left"}, {"top-center", "Top centre"}, {"top-right", "Top right"},
		{"bottom-left", "Bottom left"}, {"bottom-right", "Bottom right"},
	}
)

// syncChecks ticks the entries that match the settings.
func (m *menu) syncChecks(cfg config.Config) {
	for k, it := range m.styles {
		setChecked(it, k == cfg.WidgetStyle)
	}
	for k, it := range m.positions {
		setChecked(it, k == cfg.WidgetPosition)
	}
	setChecked(m.widget, cfg.WidgetEnabled)
	setChecked(m.onTop, cfg.WidgetOnTop)
	setChecked(m.net.alerts, cfg.NetAlerts)
	setChecked(m.net.path, cfg.NetShowPath)
	setChecked(m.net.auto, cfg.NetSpeedTestMinutes > 0)
	setChecked(m.net.icon, cfg.NetSpeedIcon)
	setChecked(m.net.badge, cfg.NetBadge)
	setChecked(m.net.badgeQuiet, cfg.NetBadgeHideQuiet)
	setChecked(m.net.badgeProvider, cfg.NetBadgeProvider)
	setChecked(m.net.badgeLink, cfg.NetBadgeLink)
	for minutes, it := range m.net.every {
		setChecked(it, minutes == cfg.NetSpeedTestMinutes)
	}
}

func setChecked(it *systray.MenuItem, on bool) {
	if on {
		it.Check()
	} else {
		it.Uncheck()
	}
}

func disabled(title string) *systray.MenuItem {
	it := systray.AddMenuItem(title, "")
	it.Disable()
	return it
}

type app struct {
	menu    *menu
	overlay *overlay
	net     *netMonitor

	appsBusy atomic.Bool // the apps card is being read

	mu       sync.Mutex
	cfg      config.Config
	network  *ui.NetData
	icon     trayicon.State
	tip      string
	tipShown time.Time
}

func onReady() {
	systray.SetIcon(trayicon.App(trayicon.Unknown))
	systray.SetTitle("Network Monitor")
	systray.SetTooltip("Network Monitor: starting…")
	cfg, _ := config.Load()

	m := &menu{}
	m.net = addNetMenu(cfg)
	systray.AddSeparator()
	m.widget = systray.AddMenuItemCheckbox("Show the meter on the desktop", "Sits on the desktop behind your apps; drag it anywhere", cfg.WidgetEnabled)
	m.onTop = systray.AddMenuItemCheckbox("Keep on top of apps (see-through, click-through)", "Floats over your apps without blocking clicks", cfg.WidgetOnTop)
	styleMenu := systray.AddMenuItem("Meter style", "")
	m.styles = map[string]*systray.MenuItem{}
	for _, s := range styleNames {
		m.styles[s.key] = styleMenu.AddSubMenuItemCheckbox(s.title, "", cfg.WidgetStyle == s.key)
	}
	posMenu := systray.AddMenuItem("Meter position", "Or drag the meter (when it is not on top)")
	m.positions = map[string]*systray.MenuItem{}
	for _, p := range posNames {
		m.positions[p.key] = posMenu.AddSubMenuItemCheckbox(p.title, "", cfg.WidgetPosition == p.key)
	}
	systray.AddSeparator()
	m.settings = systray.AddMenuItem("Settings…", "Open config.json: ping targets, limits, alerts, badge")
	m.autostart = systray.AddMenuItemCheckbox("Start with Windows", "", autostartEnabled())
	systray.AddSeparator()
	disabled("Network Monitor " + version)
	m.quit = systray.AddMenuItem("Quit", "")

	a := &app{menu: m, cfg: cfg}
	a.overlay = startOverlay(func(x, y int) {
		a.apply(func(c *config.Config) { c.WidgetPosition, c.WidgetX, c.WidgetY = "custom", x, y })
	})
	a.overlay.badge.onMoved = func(x, y int) {
		go a.apply(func(c *config.Config) { c.NetBadgeX, c.NetBadgeY = x, y })
	}
	a.net = startNetwork(a, m.net)
	a.overlay.onButton, a.overlay.onScroll = a.net.checkNow, a.net.scrollChecks
	a.overlay.onToggle = func() { a.apply((*config.Config).ToggleSpeedTest) }
	a.overlay.onApps = a.showApps
	a.overlay.speed.onClick = a.showApps

	for key, it := range m.styles {
		go a.onClick(it, func(c *config.Config) { c.WidgetStyle = key; c.WidgetEnabled = true })
	}
	for key, it := range m.positions {
		go a.onClick(it, func(c *config.Config) { c.WidgetPosition = key; c.WidgetEnabled = true })
	}
	go a.onClick(m.widget, func(c *config.Config) {
		c.WidgetEnabled = !c.WidgetEnabled
		if !c.WidgetEnabled {
			c.WidgetOnTop = false
		}
	})
	// turning "on top" on also turns the meter on
	go a.onClick(m.onTop, func(c *config.Config) {
		c.WidgetOnTop = !c.WidgetOnTop
		if c.WidgetOnTop {
			c.WidgetEnabled = true
		}
	})
	go a.onClick(m.net.alerts, func(c *config.Config) { c.NetAlerts = !c.NetAlerts })
	go a.onClick(m.net.path, func(c *config.Config) { c.NetShowPath = !c.NetShowPath })
	go a.onClick(m.net.icon, func(c *config.Config) { c.NetSpeedIcon = !c.NetSpeedIcon })
	go a.onClick(m.net.badge, func(c *config.Config) { c.NetBadge = !c.NetBadge })
	go a.onClick(m.net.badgeQuiet, func(c *config.Config) { c.NetBadgeHideQuiet = !c.NetBadgeHideQuiet })
	go a.onClick(m.net.badgeProvider, func(c *config.Config) { c.NetBadgeProvider = !c.NetBadgeProvider })
	go a.onClick(m.net.badgeLink, func(c *config.Config) { c.NetBadgeLink = !c.NetBadgeLink })
	go a.onClick(m.net.badgeHome, func(c *config.Config) { c.NetBadge, c.NetBadgeX, c.NetBadgeY = true, -1, -1 })
	go a.onClick(m.net.auto, (*config.Config).ToggleSpeedTest)
	for minutes, it := range m.net.every {
		go a.onClick(it, func(c *config.Config) { c.SetSpeedTest(minutes) })
	}
	go a.handleClicks()
}

// onClick applies change to the settings each time the item is clicked.
func (a *app) onClick(it *systray.MenuItem, change func(c *config.Config)) {
	for range it.ClickedCh {
		a.apply(change)
	}
}

// apply changes the settings and shows the result.
func (a *app) apply(change func(c *config.Config)) {
	c, err := config.Load()
	if err != nil {
		return
	}
	change(&c)
	_ = config.Save(c)
	a.menu.syncChecks(c)
	a.mu.Lock()
	a.cfg = c
	a.mu.Unlock()
	a.draw()
}

func (a *app) config() config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// setNetwork stores the latest figures and shows them.
func (a *app) setNetwork(d *ui.NetData, tip string, state trayicon.State) {
	a.mu.Lock()
	a.network = d
	if state != a.icon {
		a.icon = state
		systray.SetIcon(trayicon.App(state))
		a.tipShown = time.Time{}
	}
	// refreshed at most every few seconds so a hovered tooltip does not flicker
	if tip != a.tip && time.Since(a.tipShown) >= 5*time.Second {
		a.tip, a.tipShown = tip, time.Now()
		systray.SetTooltip(trim("Network Monitor · "+tip, 120))
	}
	a.mu.Unlock()
	a.draw()
}

// draw puts the desktop meter on screen.
func (a *app) draw() {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.cfg
	if !cfg.WidgetEnabled || a.network == nil {
		a.overlay.HideWidget()
		return
	}
	d := *a.network
	var img *image.RGBA
	compact := cfg.WidgetStyle != "bar"
	if compact {
		img = ui.RenderCard(d, a.overlay.scale)
	} else {
		img = ui.RenderBar(d, a.overlay.scale)
	}
	opt := WidgetOptions{Position: cfg.WidgetPosition, X: cfg.WidgetX, Y: cfg.WidgetY, OnTop: cfg.WidgetOnTop, Opacity: cfg.WidgetOpacity}
	if compact && d.Button != "" {
		opt.Button = ui.CompactButton(img.Bounds(), a.overlay.scale)
		opt.Apps = ui.CompactApps(img.Bounds(), a.overlay.scale)
		if d.Switch != "" {
			opt.Toggle = ui.CompactSwitch(img.Bounds(), a.overlay.scale)
		}
	}
	if compact && d.Checks != nil {
		opt.Scroll = d.Checks.Area // set while drawing
	}
	a.overlay.ShowWidget(img, opt)
}

func (a *app) handleClicks() {
	m := a.menu
	for {
		select {
		case <-m.settings.ClickedCh:
			_, _ = config.Load() // make sure the file exists
			openText(config.Path())
		case <-m.net.speed.ClickedCh:
			select {
			case a.net.speed <- struct{}{}:
			default:
			}
		case <-m.net.copy.ClickedCh:
			select {
			case a.net.copyAsk <- struct{}{}:
			default:
			}
		case <-m.net.apps.ClickedCh:
			go a.showApps()
		case <-m.net.history.ClickedCh:
			openHistory()
		case <-m.net.log.ClickedCh:
			openLog()
		case <-m.net.test.ClickedCh:
			a.net.testAlert()
		case <-m.autostart.ClickedCh:
			want := !m.autostart.Checked()
			if err := setAutostart(want); err == nil {
				setChecked(m.autostart, want)
			}
		case <-m.quit.ClickedCh:
			a.net.stop()
			a.overlay.speed.close()
			systray.Quit()
			return
		}
	}
}

// uiLevel colours a used share of a limit.
func uiLevel(pct float64) ui.Level {
	switch {
	case pct >= 90:
		return ui.Alert
	case pct >= 75:
		return ui.Warn
	}
	return ui.OK
}

// trim shortens s to at most n characters.
func trim(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// titles remembers each menu entry's text so it is only changed when it differs.
var titles sync.Map

func setTitle(it *systray.MenuItem, s string) {
	if old, ok := titles.Swap(it, s); !ok || old != s {
		it.SetTitle(s)
	}
}
