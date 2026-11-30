// Package config holds the Network Monitor's settings, kept as JSON in
// %APPDATA%\NetworkMonitor\config.json.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Config is every setting. The names starting with "net" are the ones the network
// monitor used while it was part of the Claude usage meter, so they carry over.
type Config struct {
	WidgetEnabled bool `json:"widgetEnabled"`
	// WidgetStyle is "compact" or "bar".
	WidgetStyle string `json:"widgetStyle"`
	// WidgetPosition is top-left, top-center, top-right, bottom-left, bottom-right or custom.
	WidgetPosition string  `json:"widgetPosition"`
	WidgetX        int     `json:"widgetX"`
	WidgetY        int     `json:"widgetY"`
	WidgetOnTop    bool    `json:"widgetOnTop"`
	WidgetOpacity  float64 `json:"widgetOpacity"`

	// AlertSteps are the percentages of the data limit that warn.
	AlertSteps   []float64 `json:"alertSteps"`
	AlertSound   bool      `json:"alertSound"`
	AlertSeconds int       `json:"alertSeconds"`

	// NetAlerts pops up a warning when the internet goes down or comes back, the
	// connection is slow, or the Wi-Fi signal is weak.
	NetAlerts bool `json:"netAlertsEnabled"`
	// NetSpeedIcon is the tray icon with the live download and upload speed.
	NetSpeedIcon bool `json:"netSpeedIcon"`
	// NetBadge shows the speeds on the taskbar. NetBadgeX/Y are where they were dragged
	// to; -1 means their usual place at the left of the taskbar. NetBadgeHideQuiet
	// hides them while download and upload are both under NetBadgeMinKbps.
	NetBadge          bool `json:"netBadge"`
	NetBadgeHideQuiet bool `json:"netBadgeHideQuiet"`
	// NetBadgeProvider adds the provider logo and the public IP when there is room.
	NetBadgeProvider bool `json:"netBadgeProvider"`
	// NetBadgeLink adds the Wi-Fi signal, ping and router address.
	NetBadgeLink    bool `json:"netBadgeLink"`
	NetBadgeMinKbps int  `json:"netBadgeMinKbps"`
	NetBadgeX       int  `json:"netBadgeX"`
	NetBadgeY       int  `json:"netBadgeY"`
	// NetPingTargets are the servers pinged every 2 seconds to check the connection.
	NetPingTargets []string `json:"netPingTargets"`
	// NetSlowPingMs and NetSlowLossPercent decide when the connection counts as slow.
	NetSlowPingMs      int     `json:"netSlowPingMs"`
	NetSlowLossPercent float64 `json:"netSlowLossPercent"`
	// NetWeakSignalPercent is the Wi-Fi signal that counts as weak.
	NetWeakSignalPercent int `json:"netWeakSignalPercent"`
	// NetDataLimitGB warns at each of AlertSteps of this much data in a month. 0 = no limit.
	NetDataLimitGB float64 `json:"netDataLimitGB"`
	// NetShowPath shows the connection path (provider and public IP, router, this PC) and
	// the line checks. The provider is looked up at ipinfo.io.
	NetShowPath bool `json:"netShowPath"`
	// NetSpeedTestMinutes runs a speed test this often (at least 15). 0 = only on request.
	// Each test uses data and fills the line for a few seconds.
	NetSpeedTestMinutes int `json:"netSpeedTestMinutes"`
	// NetSpeedTestLast remembers the interval so the checks can be switched back on.
	NetSpeedTestLast int `json:"netSpeedTestLastMinutes"`
}

// Default returns the default settings.
func Default() Config {
	return Config{
		WidgetEnabled: true, WidgetStyle: "compact", WidgetPosition: "top-right", WidgetX: -1, WidgetY: -1, WidgetOpacity: 0.85,
		AlertSteps: []float64{25, 50, 75, 100}, AlertSound: true, AlertSeconds: 12,
		NetAlerts: true, NetSpeedIcon: true, NetBadge: true, NetBadgeProvider: true, NetBadgeLink: true, NetBadgeMinKbps: 50, NetBadgeX: -1, NetBadgeY: -1,
		NetPingTargets: []string{"1.1.1.1", "8.8.8.8"}, NetSlowPingMs: 200, NetSlowLossPercent: 10,
		NetWeakSignalPercent: 30, NetShowPath: true,
	}
}

const (
	folder    = "NetworkMonitor"
	oldFolder = "ClaudeUsageMeter" // where the monitor kept its files before
)

func base() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return d
}

// Path is the settings file. The monitor's other files sit beside it.
func Path() string { return filepath.Join(base(), folder, "config.json") }

// Save writes the settings file.
func Save(c Config) error {
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

// Load reads the settings, creating the file on first use.
func Load() (Config, error) {
	c := Default()
	b, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		c = carryOver(filepath.Join(base(), oldFolder), filepath.Dir(Path()))
		return c, Save(c)
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Default(), err
	}
	c.tidy()
	return c, nil
}

// files the monitor keeps besides its settings
var dataFiles = []string{"network-usage.json", "network-checks.json", "line-checks.csv", "network-log.csv", "network-alerts-state.json"}

// carryOver starts from what the monitor saved while it was part of the usage meter:
// its history is copied (the originals stay) and its own settings are read. Nothing
// else is taken from that program's settings, which hold a sign-in key.
func carryOver(old, dir string) Config {
	c := Default()
	if os.MkdirAll(dir, 0o700) != nil {
		return c
	}
	for _, name := range dataFiles {
		to := filepath.Join(dir, name)
		if _, err := os.Stat(to); err == nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(old, name)); err == nil {
			_ = os.WriteFile(to, b, 0o644)
		}
	}
	b, err := os.ReadFile(filepath.Join(old, "config.json"))
	if err != nil {
		return c
	}
	var all map[string]json.RawMessage
	if json.Unmarshal(b, &all) != nil {
		return c
	}
	mine := map[string]json.RawMessage{}
	for k, v := range all {
		if strings.HasPrefix(k, "net") || k == "alertSteps" || k == "alertSound" || k == "alertSeconds" {
			mine[k] = v
		}
	}
	if b, err = json.Marshal(mine); err == nil {
		if json.Unmarshal(b, &c) != nil {
			return Default()
		}
	}
	c.tidy()
	return c
}

// tidy replaces values that make no sense.
func (c *Config) tidy() {
	d := Default()
	if c.AlertSeconds < 3 {
		c.AlertSeconds = d.AlertSeconds
	}
	if len(c.AlertSteps) == 0 {
		c.AlertSteps = d.AlertSteps
	}
	if len(c.NetPingTargets) == 0 {
		c.NetPingTargets = d.NetPingTargets
	}
	if c.NetSlowPingMs <= 0 {
		c.NetSlowPingMs = d.NetSlowPingMs
	}
	if c.NetSlowLossPercent <= 0 {
		c.NetSlowLossPercent = d.NetSlowLossPercent
	}
	if c.NetWeakSignalPercent <= 0 {
		c.NetWeakSignalPercent = d.NetWeakSignalPercent
	}
	if c.NetBadgeMinKbps <= 0 {
		c.NetBadgeMinKbps = d.NetBadgeMinKbps
	}
	if c.NetDataLimitGB < 0 {
		c.NetDataLimitGB = 0
	}
	switch {
	case c.NetSpeedTestMinutes < 0:
		c.NetSpeedTestMinutes = 0
	case c.NetSpeedTestMinutes > 0 && c.NetSpeedTestMinutes < 15:
		c.NetSpeedTestMinutes = 15
	}
}

// SetSpeedTest chooses how often the line is checked (0 = only on request).
func (c *Config) SetSpeedTest(minutes int) {
	if c.NetSpeedTestMinutes > 0 {
		c.NetSpeedTestLast = c.NetSpeedTestMinutes
	}
	if minutes > 0 {
		c.NetSpeedTestLast = minutes
	}
	c.NetSpeedTestMinutes = minutes
}

// ToggleSpeedTest switches the scheduled checks off, or back on at the last interval.
func (c *Config) ToggleSpeedTest() {
	switch {
	case c.NetSpeedTestMinutes > 0:
		c.SetSpeedTest(0)
	case c.NetSpeedTestLast > 0:
		c.SetSpeedTest(c.NetSpeedTestLast)
	default:
		c.SetSpeedTest(60)
	}
}
